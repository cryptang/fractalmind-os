package outbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
)

func TestRetry502UntilSuccess(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var calls int
	dispatcher := NewDispatcher(store, func(context.Context, Entry) error {
		calls++
		if calls < 3 {
			return errors.New("502 Bad Gateway")
		}
		return nil
	}, Settings{MaxAttempts: 5, BaseDelay: time.Second, MaxDelay: 8 * time.Second})
	dispatcher.SetClock(func() time.Time { return now })

	entry, deduped, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "hello"}, now)
	if err != nil || deduped {
		t.Fatalf("enqueue: deduped=%t err=%v", deduped, err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, store, entry.ID)
	if calls != 1 || got.Status != StatusPending || got.Attempts != 1 || got.LastError != "502 Bad Gateway" {
		t.Fatalf("first 502: calls=%d entry=%+v", calls, got)
	}
	if !got.NextAttemptAt.Equal(now.Add(time.Second)) {
		t.Fatalf("first backoff: %s", got.NextAttemptAt)
	}

	now = now.Add(500 * time.Millisecond)
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("early tick delivered again: calls=%d", calls)
	}

	now = got.NextAttemptAt
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got = mustGet(t, store, entry.ID)
	if calls != 2 || got.Status != StatusPending || got.Attempts != 2 {
		t.Fatalf("second 502: calls=%d entry=%+v", calls, got)
	}
	if !got.NextAttemptAt.Equal(now.Add(2 * time.Second)) {
		t.Fatalf("second backoff: got %s want %s", got.NextAttemptAt, now.Add(2*time.Second))
	}

	now = got.NextAttemptAt
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got = mustGet(t, store, entry.ID)
	if calls != 3 || got.Status != StatusSent || got.SentAt.IsZero() {
		t.Fatalf("success: calls=%d entry=%+v", calls, got)
	}
}

func TestRetry502DeadLetter(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var calls int
	dispatcher := NewDispatcher(store, func(context.Context, Entry) error {
		calls++
		return errors.New("502 Bad Gateway")
	}, Settings{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 8 * time.Second})
	dispatcher.SetClock(func() time.Time { return now })

	entry, _, err := store.Enqueue(Message{Channel: "slack", To: "C1", Text: "ping", DedupeKey: "alert-1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if err := dispatcher.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := mustGet(t, store, entry.ID)
		if attempt < 3 {
			if got.Status != StatusPending || got.Attempts != attempt {
				t.Fatalf("attempt %d: %+v", attempt, got)
			}
			now = got.NextAttemptAt
			continue
		}
		if got.Status != StatusDead || got.Attempts != 3 || got.LastError != "502 Bad Gateway" || got.DeadAt.IsZero() {
			t.Fatalf("dead letter: %+v", got)
		}
	}
	if calls != 3 {
		t.Fatalf("calls=%d", calls)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("dead entry was retried: calls=%d", calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "dead", entry.ID+".json")); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, entry.ID+".json")); !os.IsNotExist(err) {
		t.Fatalf("live file still present: %v", err)
	}

	again, deduped, err := store.Enqueue(Message{Channel: "slack", To: "C1", Text: "ping", DedupeKey: "alert-1"}, now)
	if err != nil || !deduped || again.ID != entry.ID || again.Status != StatusDead {
		t.Fatalf("dedupe after dead: deduped=%t again=%+v err=%v", deduped, again, err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("deduped key was delivered: calls=%d", calls)
	}
}

func TestPermanentErrorDeadLettersOnce(t *testing.T) {
	store := openTestStore(t)
	var calls int
	dispatcher := NewDispatcher(store, func(context.Context, Entry) error {
		calls++
		return errors.New("unauthorized")
	}, Settings{MaxAttempts: 5, BaseDelay: time.Millisecond, MaxDelay: time.Second})
	entry, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "nope"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, store, entry.ID)
	if calls != 1 || got.Status != StatusDead || got.LastError != "unauthorized" {
		t.Fatalf("calls=%d entry=%+v", calls, got)
	}
}

func TestDedupeKeyDoesNotSendTwice(t *testing.T) {
	store := openTestStore(t)
	var calls int
	dispatcher := NewDispatcher(store, func(context.Context, Entry) error {
		calls++
		return nil
	}, Settings{})
	first, deduped, err := store.Enqueue(Message{Channel: "telegram", To: "9", Text: "once", DedupeKey: "same"}, time.Now())
	if err != nil || deduped {
		t.Fatalf("first: deduped=%t err=%v", deduped, err)
	}
	second, deduped, err := store.Enqueue(Message{Channel: "telegram", To: "9", Text: "twice", DedupeKey: "same"}, time.Now())
	if err != nil || !deduped || second.ID != first.ID || second.Text != "once" {
		t.Fatalf("second: deduped=%t second=%+v err=%v", deduped, second, err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	third, deduped, err := store.Enqueue(Message{Channel: "telegram", To: "9", Text: "again", DedupeKey: "same"}, time.Now())
	if err != nil || !deduped || third.Status != StatusSent {
		t.Fatalf("after send: deduped=%t third=%+v err=%v", deduped, third, err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("external deliveries=%d", calls)
	}
}

func TestDedupeScopeIncludesChannelRecipientAndAgent(t *testing.T) {
	store := openTestStore(t)
	now := time.Now()
	first, deduped, err := store.Enqueue(Message{Channel: "telegram", To: "one", Text: "first", Agent: "alpha", DedupeKey: "same"}, now)
	if err != nil || deduped {
		t.Fatalf("first enqueue: deduped=%t err=%v", deduped, err)
	}
	for _, msg := range []Message{
		{Channel: "telegram", To: "two", Text: "other recipient", Agent: "alpha", DedupeKey: "same"},
		{Channel: "slack", To: "one", Text: "other channel", Agent: "alpha", DedupeKey: "same"},
		{Channel: "telegram", To: "one", Text: "other agent", Agent: "beta", DedupeKey: "same"},
	} {
		entry, wasDeduped, err := store.Enqueue(msg, now)
		if err != nil || wasDeduped || entry.ID == first.ID {
			t.Fatalf("scope collision for %+v: entry=%+v deduped=%t err=%v", msg, entry, wasDeduped, err)
		}
	}
	match, wasDeduped, err := store.Enqueue(Message{Channel: "telegram", To: "one", Text: "repeat", Agent: "alpha", DedupeKey: "same"}, now)
	if err != nil || !wasDeduped || match.ID != first.ID {
		t.Fatalf("matching dedupe: entry=%+v deduped=%t err=%v", match, wasDeduped, err)
	}
}

func TestStoreDirectoryLockAndRelease(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("second store unexpectedly acquired directory lock")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("open after release: %v", err)
	}
	defer reopened.Close()
}

func TestOpenQuarantinesCorruptEntry(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	good, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "healthy"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("open with corrupt entry: %v", err)
	}
	defer reopened.Close()
	if _, err := reopened.Get(good.ID); err != nil {
		t.Fatalf("healthy entry did not recover: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, corruptDirName, "broken.json")); err != nil {
		t.Fatalf("corrupt entry was not quarantined: %v", err)
	}
}

func TestCrashAfterChannelAcceptBeforeSentReplaysAtLeastOnce(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "replay", DedupeKey: "crash"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimDue(time.Now().Add(time.Second))
	if err != nil || len(claimed) != 1 || claimed[0].ID != entry.ID {
		t.Fatalf("claim: %+v err=%v", claimed, err)
	}
	// Simulate the channel accepting this attempt, followed by a process crash
	// before the dispatcher could persist MarkSent.
	channelAccepts := 1
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	dispatcher := NewDispatcher(reopened, func(context.Context, Entry) error {
		channelAccepts++
		return nil
	}, Settings{})
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if channelAccepts != 2 || mustGet(t, reopened, entry.ID).Status != StatusSent {
		t.Fatalf("at-least-once recovery: accepts=%d entry=%+v", channelAccepts, mustGet(t, reopened, entry.ID))
	}
}

func TestQuietHoursQueueAndReleaseInOrder(t *testing.T) {
	loc := mustLoc(t, "Asia/Shanghai")
	quiet := time.Date(2026, 12, 7, 23, 30, 0, 0, loc)
	windows := []configv2.QuietWindow{{
		Channel:  "telegram.main",
		Timezone: "Asia/Shanghai",
		Start:    "22:00",
		End:      "08:00",
	}}
	release, err := ReleaseAt(quiet, windows, "", "telegram", "xiaoyi")
	if err != nil {
		t.Fatal(err)
	}
	wantRelease := time.Date(2026, 12, 8, 8, 0, 0, 0, loc)
	if !release.Equal(wantRelease) {
		t.Fatalf("release: got %s want %s", release, wantRelease)
	}
	outside, err := ReleaseAt(time.Date(2026, 12, 7, 12, 0, 0, 0, loc), windows, "", "telegram", "")
	if err != nil || !outside.IsZero() {
		t.Fatalf("noon should be outside quiet hours: %s err=%v", outside, err)
	}
	dayWindow := []configv2.QuietWindow{{Channel: "slack", Timezone: "Asia/Shanghai", Start: "09:00", End: "17:00"}}
	morning := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	dayEnd, err := ReleaseAt(morning, dayWindow, "", "slack", "")
	if err != nil || !dayEnd.Equal(time.Date(2026, 12, 7, 17, 0, 0, 0, loc)) {
		t.Fatalf("same-day release: %s err=%v", dayEnd, err)
	}

	store := openTestStore(t)
	var got []string
	dispatcher := NewDispatcher(store, func(_ context.Context, entry Entry) error {
		got = append(got, entry.Text)
		return nil
	}, Settings{})
	now := quiet
	dispatcher.SetClock(func() time.Time { return now })
	if _, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "first", NotBefore: release}, now); err != nil {
		t.Fatal(err)
	}
	now = quiet.Add(time.Second)
	if _, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "second", NotBefore: release}, now); err != nil {
		t.Fatal(err)
	}
	now = quiet
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("sent during quiet hours: %v", got)
	}
	now = wantRelease
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("release order: %v", got)
	}
}

func TestNamedQuietWindowDoesNotMatchAnotherNamedChannel(t *testing.T) {
	loc := mustLoc(t, "Asia/Shanghai")
	now := time.Date(2026, 12, 7, 23, 30, 0, 0, loc)
	windows := []configv2.QuietWindow{{Channel: "feishu.xiaoyi", Timezone: "Asia/Shanghai", Start: "22:00", End: "08:00"}}
	wrong, err := ReleaseAt(now, windows, "", "feishu.terra", "")
	if err != nil || !wrong.IsZero() {
		t.Fatalf("named rule held another Feishu bot: release=%s err=%v", wrong, err)
	}
	bare, err := ReleaseAt(now, windows, "", "feishu", "")
	if err != nil || !bare.IsZero() {
		t.Fatalf("named rule held unresolved Feishu channel: release=%s err=%v", bare, err)
	}
	right, err := ReleaseAt(now, windows, "", "feishu.xiaoyi", "")
	if err != nil || right.IsZero() {
		t.Fatalf("named rule did not match named Feishu bot: release=%s err=%v", right, err)
	}
}

func TestUrgentBypassesQuietHours(t *testing.T) {
	loc := mustLoc(t, "Asia/Shanghai")
	quiet := time.Date(2026, 12, 7, 23, 30, 0, 0, loc)
	windows := []configv2.QuietWindow{{
		Agent:    "xiaoyi",
		Timezone: "Asia/Shanghai",
		Start:    "22:00",
		End:      "08:00",
	}}
	release, err := ReleaseAt(quiet, windows, "Asia/Shanghai", "telegram", "xiaoyi")
	if err != nil || release.IsZero() {
		t.Fatalf("xiaoyi should be quiet: %s err=%v", release, err)
	}
	other, err := ReleaseAt(quiet, windows, "Asia/Shanghai", "telegram", "ops")
	if err != nil || !other.IsZero() {
		t.Fatalf("ops is outside xiaoyi's window: %s err=%v", other, err)
	}

	store := openTestStore(t)
	var got []string
	dispatcher := NewDispatcher(store, func(_ context.Context, entry Entry) error {
		got = append(got, entry.Text)
		return nil
	}, Settings{})
	dispatcher.SetClock(func() time.Time { return quiet })
	if _, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "later", Agent: "xiaoyi", NotBefore: release}, quiet); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "now", Agent: "xiaoyi", Urgent: true}, quiet); err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "now" {
		t.Fatalf("urgent delivery: %v", got)
	}
}

func TestRestartResumesPending(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := store.Enqueue(Message{Channel: "imessage", To: "+1", Text: "still here"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	var got string
	dispatcher := NewDispatcher(reloaded, func(_ context.Context, entry Entry) error {
		got = entry.Text
		return nil
	}, Settings{})
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got != "still here" {
		t.Fatalf("recovered text: %q", got)
	}
	sent := mustGet(t, reloaded, entry.ID)
	if sent.Status != StatusSent {
		t.Fatalf("status: %+v", sent)
	}
}

func TestRestartRetriesSending(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := store.Enqueue(Message{Channel: "discord", To: "9", Text: "claimed"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimDue(time.Now().Add(time.Second))
	if err != nil || len(claimed) != 1 || claimed[0].Status != StatusSending {
		t.Fatalf("claim: %+v err=%v", claimed, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	got := mustGet(t, reloaded, entry.ID)
	if got.Status != StatusPending {
		t.Fatalf("sending entry was not resumed: %+v", got)
	}
	var calls int
	dispatcher := NewDispatcher(reloaded, func(context.Context, Entry) error {
		calls++
		return nil
	}, Settings{})
	if err := dispatcher.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || mustGet(t, reloaded, entry.ID).Status != StatusSent {
		t.Fatalf("calls=%d status=%s", calls, mustGet(t, reloaded, entry.ID).Status)
	}
}

func TestConcurrentEnqueueSameDedupeKey(t *testing.T) {
	store := openTestStore(t)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry, _, err := store.Enqueue(Message{Channel: "telegram", To: "1", Text: "race", DedupeKey: "one"}, time.Now())
			if err != nil {
				t.Errorf("enqueue: %v", err)
				return
			}
			ids <- entry.ID
		}()
	}
	wg.Wait()
	close(ids)
	var first string
	for id := range ids {
		if first == "" {
			first = id
		} else if id != first {
			t.Fatalf("dedupe raced: %s vs %s", first, id)
		}
	}
}

func TestUseQueue(t *testing.T) {
	cases := []struct {
		config, request string
		async           bool
		want            bool
		wantErr         bool
	}{
		{config: "", request: "", want: false},
		{config: configv2.DeliverySync, request: "", want: false},
		{config: configv2.DeliveryOutbox, request: "", want: true},
		{config: configv2.DeliverySync, async: true, want: true},
		{config: configv2.DeliverySync, request: configv2.DeliveryOutbox, want: true},
		{config: configv2.DeliveryOutbox, request: configv2.DeliverySync, want: false},
		{config: configv2.DeliverySync, request: configv2.DeliverySync, async: true, wantErr: true},
		{config: configv2.DeliverySync, request: "queue", wantErr: true},
	}
	for _, tc := range cases {
		got, err := UseQueue(tc.config, tc.async, tc.request)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("UseQueue(%q, %t, %q) want error", tc.config, tc.async, tc.request)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("UseQueue(%q, %t, %q)=%t err=%v want %t", tc.config, tc.async, tc.request, got, err, tc.want)
		}
	}
}

func TestBackoffCaps(t *testing.T) {
	base := time.Second
	max := 8 * time.Second
	if Backoff(1, base, max) != time.Second || Backoff(2, base, max) != 2*time.Second || Backoff(3, base, max) != 4*time.Second || Backoff(4, base, max) != 8*time.Second || Backoff(10, base, max) != 8*time.Second {
		t.Fatalf("backoff: %s %s %s %s %s", Backoff(1, base, max), Backoff(2, base, max), Backoff(3, base, max), Backoff(4, base, max), Backoff(10, base, max))
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return store
}

func mustGet(t *testing.T, store *Store, id string) Entry {
	t.Helper()
	entry, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
