package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/approvals"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/channels"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/router"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

type fakeApprovalTransport struct {
	sent    []channels.ApprovalCard
	updated []channels.ApprovalCard
	err     error
}

type approvalTestAdapter struct{ requests []localruntime.Request }

func (a *approvalTestAdapter) Name() string { return "testRuntime" }
func (a *approvalTestAdapter) Capabilities() localruntime.Capabilities {
	return localruntime.Capabilities{DurableQueue: true}
}
func (a *approvalTestAdapter) Presence(context.Context, localruntime.Target) localruntime.Presence {
	return localruntime.Online
}
func (a *approvalTestAdapter) Deliver(_ context.Context, _ localruntime.Target, req localruntime.Request) localruntime.Result {
	a.requests = append(a.requests, req)
	return localruntime.Result{Status: localruntime.Queued, EnvelopeID: req.Envelope.ID}
}

func (f *fakeApprovalTransport) SendApprovalCard(_ context.Context, _, _, _ string, card channels.ApprovalCard) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, card)
	return "99", nil
}
func (f *fakeApprovalTransport) UpdateApprovalCard(_ context.Context, _, _, _, _ string, card channels.ApprovalCard) error {
	f.updated = append(f.updated, card)
	return nil
}

func approvalTestConfig(t *testing.T) *configv2.Config {
	t.Helper()
	return &configv2.Config{DataDir: t.TempDir(), Agents: map[string]configv2.Agent{"xiaoyi": {Runtime: configv2.RuntimeGeminiApp, Session: "c_01234567"}}}
}

func TestApprovalCallbackWritesOneStructuredInboxEvent(t *testing.T) {
	cfg := approvalTestConfig(t)
	transport := &fakeApprovalTransport{}
	svc := newApprovalService(cfg, transport, nil)
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }
	svc.store = newApprovalStoreForTest(cfg.Paths().Approvals(), now)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "telegram", ChatID: "42", Summary: "Deploy", ExpiresInSecond: 60})
	if err != nil {
		t.Fatal(err)
	}
	cb := channels.ApprovalCallback{Channel: "telegram", ApprovalID: a.ApprovalID, Decision: "approved", Actor: "7", ChatID: "42", MessageID: "99"}
	if err := svc.HandleCallback(context.Background(), cb); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleCallback(context.Background(), cb); err != nil {
		t.Fatal(err)
	}
	// Simulate a gateway restart before a platform retries the same callback.
	// The persisted state/receipt must still suppress a second inbox event.
	restarted := newApprovalService(cfg, transport, nil)
	restarted.now = svc.now
	if err := restarted.HandleCallback(context.Background(), cb); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(cfg.Paths().Inbox("xiaoyi"))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			files = append(files, e.Name())
		}
	}
	if len(files) != 1 || files[0] != approvalEventName(a.ApprovalID) {
		t.Fatalf("inbox files=%v", files)
	}
	env, prompt, err := localruntime.ReadInboxFile(filepath.Join(cfg.Paths().Inbox("xiaoyi"), files[0]))
	if err != nil || env.Source != "approval" || env.SelectedAgent != "xiaoyi" || env.Text == "" || prompt == "" {
		t.Fatalf("envelope=%+v prompt=%q err=%v", env, prompt, err)
	}
	var event approvalResultEvent
	if err := json.Unmarshal([]byte(env.Text), &event); err != nil || event.ApprovalID != a.ApprovalID || event.Decision != "approved" || event.Actor != "7" || event.Timestamp == "" {
		t.Fatalf("approval event=%+v err=%v", event, err)
	}
	if len(transport.updated) != 1 {
		t.Fatalf("card updates=%d", len(transport.updated))
	}
}

func TestApprovalCallbackExpiryDoesNotWriteInbox(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, nil)
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }
	svc.store = newApprovalStoreForTest(cfg.Paths().Approvals(), now)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "feishu", ChatID: "oc_x", Summary: "Delete", ExpiresInSecond: 1})
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return now.Add(time.Second) }
	if err := svc.HandleCallback(context.Background(), channels.ApprovalCallback{Channel: "feishu", ApprovalID: a.ApprovalID, Decision: "approved", Actor: "ou_x", ChatID: "oc_x", MessageID: "99"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.Paths().Inbox("xiaoyi")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired approval wrote inbox: %v", err)
	}
}

func TestApprovalHTTPCreateAndDecision(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, nil)
	server := &Server{approvals: svc}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/approvals", bytes.NewBufferString(`{"agent":"xiaoyi","channel":"telegram","chat_id":"42","summary":"Deploy","expires_in_seconds":60}`))
	request.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	server.handleApprovals(rec, request)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created approvalResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Approval == nil {
		t.Fatalf("create response=%s err=%v", rec.Body.String(), err)
	}
	decision := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/"+created.Approval.ApprovalID+"/decision", bytes.NewBufferString(`{"decision":"rejected","actor":"cli"}`))
	decision.RemoteAddr = "127.0.0.1:12345"
	rec = httptest.NewRecorder()
	server.handleApprovals(rec, decision)
	if rec.Code != http.StatusOK {
		t.Fatalf("decision status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestApprovalHTTPLocalFeishuDecisionsSkipPlatformBinding(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, nil)
	server := &Server{approvals: svc}
	for _, tc := range []struct {
		name, channel, chatID string
	}{
		{name: "private", channel: "feishu.xiaoyi", chatID: "ou_alice"},
		{name: "group", channel: "feishu", chatID: "oc_release"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: tc.channel, ChatID: tc.chatID, Summary: "Deploy", ExpiresInSecond: 60})
			if err != nil {
				t.Fatal(err)
			}
			decision := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/"+a.ApprovalID+"/decision", bytes.NewBufferString(`{"decision":"approved","actor":"local-cli"}`))
			decision.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			server.handleApprovals(rec, decision)
			if rec.Code != http.StatusOK {
				t.Fatalf("decision status=%d body=%s", rec.Code, rec.Body.String())
			}
			stored, err := svc.store.Get(a.ApprovalID)
			if err != nil || stored.Status != approvals.StatusApproved || !stored.EventWritten {
				t.Fatalf("stored approval=%+v err=%v", stored, err)
			}
			path := filepath.Join(cfg.Paths().Inbox("xiaoyi"), approvalEventName(a.ApprovalID))
			env, _, err := localruntime.ReadInboxFile(path)
			if err != nil || env.Source != "approval" || env.SelectedAgent != "xiaoyi" {
				t.Fatalf("result event=%+v err=%v", env, err)
			}
		})
	}
}

func TestApprovalResultUsesConfiguredRuntimeInsteadOfDirectInboxWrite(t *testing.T) {
	cfg := approvalTestConfig(t)
	cfg.Agents["xiaoyi"] = configv2.Agent{Runtime: "testRuntime"}
	adapter := &approvalTestAdapter{}
	rt := router.New(cfg, map[string]localruntime.Adapter{"testRuntime": adapter})
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, rt)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "telegram", ChatID: "42", Summary: "Deploy", ExpiresInSecond: 60})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleCallback(context.Background(), channels.ApprovalCallback{Channel: "telegram", ApprovalID: a.ApprovalID, Decision: "approved", Actor: "7", ChatID: "42", MessageID: "99"}); err != nil {
		t.Fatal(err)
	}
	if len(adapter.requests) != 1 || adapter.requests[0].Envelope.Source != "approval" || adapter.requests[0].Envelope.SelectedAgent != "xiaoyi" {
		t.Fatalf("runtime requests=%+v", adapter.requests)
	}
	if _, err := os.Stat(cfg.Paths().Inbox("xiaoyi")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("approval bypassed configured runtime and wrote inbox: %v", err)
	}
}

func TestFeishuPrivateApprovalUsesMessageIDAndNamedReceiver(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, nil)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "feishu.xiaoyi", ReceiverID: "cli_xiaoyi", ChatID: "ou_alice", Summary: "Deploy", ExpiresInSecond: 60})
	if err != nil {
		t.Fatal(err)
	}
	if a.ReceiverID != "cli_xiaoyi" {
		t.Fatalf("receiver_id=%q", a.ReceiverID)
	}
	wrong := channels.ApprovalCallback{Channel: "feishu", ReceiverID: "cli_xiaoyi", ApprovalID: a.ApprovalID, Decision: "approved", ChatID: "oc_direct", MessageID: "wrong"}
	if err := svc.HandleCallback(context.Background(), wrong); err == nil {
		t.Fatal("expected wrong Feishu message ID to be rejected")
	}
	valid := wrong
	valid.MessageID = "99"
	if err := svc.HandleCallback(context.Background(), valid); err != nil {
		t.Fatalf("private callback should bind by message ID: %v", err)
	}
}

func TestFeishuGroupApprovalRequiresChatAndMessageID(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{}, nil)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "feishu", ChatID: "oc_group", Summary: "Deploy", ExpiresInSecond: 60})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleCallback(context.Background(), channels.ApprovalCallback{Channel: "feishu", ApprovalID: a.ApprovalID, Decision: "approved", ChatID: "oc_other", MessageID: "99"}); err == nil {
		t.Fatal("expected group chat mismatch")
	}
	if err := svc.HandleCallback(context.Background(), channels.ApprovalCallback{Channel: "feishu", ApprovalID: a.ApprovalID, Decision: "approved", ChatID: "oc_group", MessageID: "wrong"}); err == nil {
		t.Fatal("expected group message mismatch")
	}
}

func newApprovalStoreForTest(dir string, now time.Time) *approvals.Store {
	store := approvals.NewStore(dir)
	// Store's clock is intentionally private. The service-only test controls
	// expiry through its requested lifetime, so the real Store clock is fine.
	_ = now
	return store
}
