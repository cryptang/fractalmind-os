package followup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

func TestScheduleDedupeCancelAndRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	due := now.Add(2 * time.Hour)
	first, deduped, err := store.Schedule("xiaoyi", "recheck the deploy", "deploy", due, now)
	if err != nil || deduped || first.Status != StatusPending || first.ID == "" {
		t.Fatalf("schedule: %+v deduped=%v err=%v", first, deduped, err)
	}
	again, deduped, err := store.Schedule("xiaoyi", "a different prompt", "deploy", due.Add(time.Hour), now)
	if err != nil || !deduped || again.ID != first.ID || again.Prompt != first.Prompt {
		t.Fatalf("dedupe: %+v deduped=%v err=%v", again, deduped, err)
	}
	other, _, err := store.Schedule("burry", "other", "", due, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Cancel("", "deploy"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Cancel(first.ID, ""); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second cancel: %v", err)
	}
	if _, err := store.Cancel(other.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := store.List(""); len(got) != 0 {
		t.Fatalf("active after cancel: %+v", got)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.Get(first.ID)
	if err != nil || loaded.Status != StatusCancelled || loaded.Agent != "xiaoyi" {
		t.Fatalf("restart load: %+v %v", loaded, err)
	}
	replaced, deduped, err := reopened.Schedule("xiaoyi", "recheck again", "deploy", due, now)
	if err != nil || deduped || replaced.ID == first.ID {
		t.Fatalf("reschedule after cancel: %+v deduped=%v err=%v", replaced, deduped, err)
	}
}

func TestDueTimerWritesInboxOnceAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	inbox := filepath.Join(t.TempDir(), "inbox", "xiaoyi")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	future, _, err := store.Schedule("xiaoyi", "not yet", "", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	dueTimer, _, err := store.Schedule("xiaoyi", "check the job", "job", now.Add(-time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	sched := NewScheduler(reopened, time.Hour, func(_ context.Context, timer Timer) error {
		calls++
		env := localruntime.Envelope{
			ID:            timer.ID,
			ReceivedAt:    now.Format(time.RFC3339Nano),
			Source:        "followup",
			Channel:       "followup",
			SelectedAgent: timer.Agent,
			Text:          timer.Prompt,
			CoalesceKey:   "followup:" + timer.ID,
		}
		_, err := localruntime.WriteInbox(inbox, env, timer.Prompt)
		return err
	})
	sched.now = func() time.Time { return now }
	sched.Poll(context.Background())
	sched.Poll(context.Background())
	if calls != 1 {
		t.Fatalf("deliveries: %d", calls)
	}
	entries, err := os.ReadDir(inbox)
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".json" {
			files++
		}
	}
	if files != 1 {
		t.Fatalf("inbox files: %d", files)
	}
	got, err := reopened.Get(dueTimer.ID)
	if err != nil || got.Status != StatusDone {
		t.Fatalf("done timer: %+v %v", got, err)
	}
	still, err := reopened.Get(future.ID)
	if err != nil || still.Status != StatusPending {
		t.Fatalf("future timer: %+v %v", still, err)
	}

	restarted, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	again := NewScheduler(restarted, time.Hour, func(context.Context, Timer) error {
		t.Fatal("done and future timers must not fire")
		return nil
	})
	again.now = func() time.Time { return now }
	again.Poll(context.Background())
}

func TestCancelledTimerDoesNotFire(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	timer, _, err := store.Schedule("xiaoyi", "nope", "once", now.Add(-time.Second), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Cancel(timer.ID, ""); err != nil {
		t.Fatal(err)
	}
	sched := NewScheduler(store, time.Hour, func(context.Context, Timer) error {
		t.Fatal("cancelled timer fired")
		return nil
	})
	sched.Poll(context.Background())
}

func TestDedupeScheduleIsRaceFree(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	var wg sync.WaitGroup
	ids := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			timer, _, err := store.Schedule("xiaoyi", "same", "key", now.Add(time.Minute), now)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- timer.ID
		}()
	}
	wg.Wait()
	close(ids)
	var first string
	for id := range ids {
		if first == "" {
			first = id
		} else if id != first {
			t.Fatalf("dedupe split into %s and %s", first, id)
		}
	}
	if len(store.List("")) != 1 {
		t.Fatalf("list: %+v", store.List(""))
	}
}

func TestParseWhen(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	got, err := ParseWhen("2h", "", now)
	if err != nil || !got.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("delay: %v %v", got, err)
	}
	got, err = ParseWhen("", "2026-12-08T03:04:05Z", now)
	if err != nil || got.Format(time.RFC3339) != "2026-12-08T03:04:05Z" {
		t.Fatalf("at: %v %v", got, err)
	}
	if _, err := ParseWhen("2h", "2026-12-08T03:04:05Z", now); err == nil {
		t.Fatal("both delay and at accepted")
	}
	if _, err := ParseWhen("", "", now); err == nil {
		t.Fatal("neither accepted")
	}
	if _, err := ParseWhen("-1s", "", now); err == nil {
		t.Fatal("negative delay accepted")
	}
}
