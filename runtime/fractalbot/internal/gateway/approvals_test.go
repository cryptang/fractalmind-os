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
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

type fakeApprovalTransport struct {
	sent    []channels.ApprovalCard
	updated []channels.ApprovalCard
	err     error
}

func (f *fakeApprovalTransport) SendApprovalCard(_ context.Context, _, _ string, card channels.ApprovalCard) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, card)
	return "99", nil
}
func (f *fakeApprovalTransport) UpdateApprovalCard(_ context.Context, _, _, _ string, card channels.ApprovalCard) error {
	f.updated = append(f.updated, card)
	return nil
}

func approvalTestConfig(t *testing.T) *configv2.Config {
	t.Helper()
	return &configv2.Config{DataDir: t.TempDir(), Agents: map[string]configv2.Agent{"xiaoyi": {}}}
}

func TestApprovalCallbackWritesOneStructuredInboxEvent(t *testing.T) {
	cfg := approvalTestConfig(t)
	transport := &fakeApprovalTransport{}
	svc := newApprovalService(cfg, transport)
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
	restarted := newApprovalService(cfg, transport)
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
	svc := newApprovalService(cfg, &fakeApprovalTransport{})
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }
	svc.store = newApprovalStoreForTest(cfg.Paths().Approvals(), now)
	a, err := svc.Request(context.Background(), approvalRequest{Agent: "xiaoyi", Channel: "feishu", ChatID: "oc_x", Summary: "Delete", ExpiresInSecond: 1})
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return now.Add(time.Second) }
	if err := svc.HandleCallback(context.Background(), channels.ApprovalCallback{Channel: "feishu", ApprovalID: a.ApprovalID, Decision: "approved", Actor: "ou_x", ChatID: "oc_x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.Paths().Inbox("xiaoyi")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired approval wrote inbox: %v", err)
	}
}

func TestApprovalHTTPCreateAndDecision(t *testing.T) {
	cfg := approvalTestConfig(t)
	svc := newApprovalService(cfg, &fakeApprovalTransport{})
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

func newApprovalStoreForTest(dir string, now time.Time) *approvals.Store {
	store := approvals.NewStore(dir)
	// Store's clock is intentionally private. The service-only test controls
	// expiry through its requested lifetime, so the real Store clock is fine.
	_ = now
	return store
}
