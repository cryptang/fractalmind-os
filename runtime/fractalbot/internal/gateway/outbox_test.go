package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/channels"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/outbox"
)

func TestMessageSendStaysSynchronousByDefault(t *testing.T) {
	server, telegram := newOutboxSendServer(t)
	rec := postSend(server, `{"channel":"telegram","to":"1","text":"plain"}`)
	if rec.Code != http.StatusOK || telegram.lastText != "plain" {
		t.Fatalf("sync send: %d %s %q", rec.Code, rec.Body.String(), telegram.lastText)
	}
	entries, err := os.ReadDir(server.config.Paths().Outbox())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			t.Fatalf("sync send wrote an outbox file: %s", entry.Name())
		}
	}
}

func TestAsyncSendQueuesUntilDispatch(t *testing.T) {
	server, telegram := newOutboxSendServer(t)
	rec := postSend(server, `{"channel":"telegram","to":"1","text":"later","async":true,"dedupe_key":"k1"}`)
	if rec.Code != http.StatusAccepted || telegram.lastText != "" {
		t.Fatalf("queued: %d %s sent=%q", rec.Code, rec.Body.String(), telegram.lastText)
	}
	var payload messageSendResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.Status != "queued" || payload.ID == "" {
		t.Fatalf("payload: %v %s", err, rec.Body.String())
	}
	again := postSend(server, `{"channel":"telegram","to":"1","text":"later","delivery_mode":"outbox","dedupe_key":"k1"}`)
	var duplicate messageSendResponse
	if err := json.Unmarshal(again.Body.Bytes(), &duplicate); err != nil || again.Code != http.StatusAccepted || !duplicate.Deduped || duplicate.ID != payload.ID {
		t.Fatalf("dedupe: %d %s err=%v", again.Code, again.Body.String(), err)
	}
	if err := server.outbox.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if telegram.lastText != "later" {
		t.Fatalf("dispatched text: %q", telegram.lastText)
	}
	if err := server.outbox.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	third := postSend(server, `{"channel":"telegram","to":"1","text":"later","async":true,"dedupe_key":"k1"}`)
	if third.Code != http.StatusOK || !strings.Contains(third.Body.String(), `"deduped":true`) {
		t.Fatalf("sent dedupe: %d %s", third.Code, third.Body.String())
	}
}

func TestQueuedSharedChannelKeepsAgentPrefix(t *testing.T) {
	server, _ := newOutboxSendServer(t)
	rec := postSend(server, `{"channel":"telegram","to":"1","text":"queued update","agent":"cloudbank","async":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body.String())
	}
	var payload messageSendResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	entry := mustOutbox(t, server.outboxStore, payload.ID)
	if entry.Text != "[cloudbank] queued update" {
		t.Fatalf("queued shared message bypassed agent prefix: %q", entry.Text)
	}
}

func TestQueuedFeishuUsesResolvedInstanceForQuietHours(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 23, 30, 0, 0, loc)
	store, err := outbox.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := channels.NewManager(nil, nil)
	for _, spec := range []struct{ name, appID string }{{"assistant", "cli_assistant"}, {"xiaoyi", "cli_xiaoyi"}} {
		bot, err := channels.NewNamedFeishuBot(spec.name, spec.appID, "test-secret", "", nil, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := manager.Register(bot); err != nil {
			t.Fatal(err)
		}
	}
	server := &Server{
		config: &configv2.Config{
			Timezone: "Asia/Shanghai",
			QuietHours: []configv2.QuietWindow{{
				Channel: "feishu.assistant", Timezone: "Asia/Shanghai", Start: "22:00", End: "08:00",
			}},
		},
		channels:    manager,
		outboxStore: store,
		now:         func() time.Time { return now },
	}
	queue := func(receiverID string) outbox.Entry {
		rec := httptest.NewRecorder()
		server.enqueueOutbox(rec, messageSendRequest{Channel: "feishu", To: "oc_shared", Text: "notice", ReceiverID: receiverID})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("queue %s: %d %s", receiverID, rec.Code, rec.Body.String())
		}
		var payload messageSendResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return mustOutbox(t, store, payload.ID)
	}
	assistant := queue("cli_assistant")
	if assistant.Channel != "feishu.assistant" || assistant.NotBefore.IsZero() {
		t.Fatalf("assistant was not resolved and held: %+v", assistant)
	}
	xiaoyi := queue("cli_xiaoyi")
	if xiaoyi.Channel != "feishu.xiaoyi" || !xiaoyi.NotBefore.IsZero() {
		t.Fatalf("xiaoyi incorrectly matched assistant quiet window: %+v", xiaoyi)
	}
}

func TestConfigDeliveryModeUsesOutbox(t *testing.T) {
	server, telegram := newOutboxSendServer(t)
	server.config.DeliveryMode = configv2.DeliveryOutbox
	rec := postSend(server, `{"channel":"telegram","to":"1","text":"from config"}`)
	if rec.Code != http.StatusAccepted || telegram.lastText != "" {
		t.Fatalf("config outbox: %d %s sent=%q", rec.Code, rec.Body.String(), telegram.lastText)
	}
	forced := postSend(server, `{"channel":"telegram","to":"1","text":"immediate","delivery_mode":"sync"}`)
	if forced.Code != http.StatusOK || telegram.lastText != "immediate" {
		t.Fatalf("explicit sync: %d %s sent=%q", forced.Code, forced.Body.String(), telegram.lastText)
	}
}

func TestQuietHoursHoldUntilReleaseAndUrgentPasses(t *testing.T) {
	server, telegram := newOutboxSendServer(t)
	server.config.QuietHours = []configv2.QuietWindow{{
		Channel:  "telegram",
		Timezone: "Asia/Shanghai",
		Start:    "22:00",
		End:      "08:00",
	}}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	current := time.Date(2026, 12, 7, 23, 30, 0, 0, loc)
	server.now = func() time.Time { return current }
	server.outbox.SetClock(func() time.Time { return current })

	held := postSend(server, `{"channel":"telegram","to":"1","text":"tomorrow","async":true}`)
	urgent := postSend(server, `{"channel":"telegram","to":"1","text":"now","async":true,"urgent":true}`)
	if held.Code != http.StatusAccepted || urgent.Code != http.StatusAccepted {
		t.Fatalf("accept: held=%d urgent=%d", held.Code, urgent.Code)
	}
	var heldPayload messageSendResponse
	if err := json.Unmarshal(held.Body.Bytes(), &heldPayload); err != nil || heldPayload.ID == "" {
		t.Fatalf("held payload: %v %s", err, held.Body.String())
	}
	if err := server.outbox.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if telegram.lastText != "now" {
		t.Fatalf("urgent text: %q", telegram.lastText)
	}
	waiting, err := server.outboxStore.Get(heldPayload.ID)
	if err != nil || waiting.Status != outbox.StatusPending {
		t.Fatalf("quiet entry: %+v err=%v", waiting, err)
	}
	current = time.Date(2026, 12, 8, 8, 0, 0, 0, loc)
	if err := server.outbox.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if telegram.lastText != "tomorrow" {
		t.Fatalf("released text: %q", telegram.lastText)
	}
}

func TestOutboxSurvivesRestart(t *testing.T) {
	server, telegram := newOutboxSendServer(t)
	rec := postSend(server, `{"channel":"telegram","to":"1","text":"after restart","async":true}`)
	var payload messageSendResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.ID == "" {
		t.Fatalf("queue: %v %s", err, rec.Body.String())
	}
	if err := server.outboxStore.Close(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := outbox.Open(server.config.Paths().Outbox())
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	var delivered string
	dispatcher := outbox.NewDispatcher(reloaded, func(_ context.Context, entry outbox.Entry) error {
		delivered = entry.Text
		return nil
	}, outbox.Settings{})
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if delivered != "after restart" || telegram.lastText != "" {
		t.Fatalf("recovered %q channel %q", delivered, telegram.lastText)
	}
	if must := mustOutbox(t, reloaded, payload.ID); must.Status != outbox.StatusSent {
		t.Fatalf("status: %+v", must)
	}
}

func mustOutbox(t *testing.T, store *outbox.Store, id string) outbox.Entry {
	t.Helper()
	entry, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func newOutboxSendServer(t *testing.T) (*Server, *fakeSendChannel) {
	t.Helper()
	server, err := newTestServer(t)
	if err != nil {
		t.Fatal(err)
	}
	telegram := &fakeSendChannel{name: "telegram", running: true}
	if err := server.channels.Register(telegram); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Stop(); err != nil {
			t.Errorf("stop server: %v", err)
		}
	})
	return server, telegram
}

func postSend(server *Server, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	server.handleMessageSend(rec, httptest.NewRequest(http.MethodPost, "/api/v1/message/send", strings.NewReader(body)))
	return rec
}
