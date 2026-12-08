package followup

import (
	"context"
	"log"
	"sync"
	"time"
)

// DeliverFunc hands a due timer to the process that owns agent runtimes.
// It must be safe to call again for the same timer id. Follow-up delivery is
// at-least-once: a crash after a runtime accepts a timer but before StatusDone
// is persisted replays it on restart. Inbox runtimes coalesce the still-pending
// envelope on its timer ID, but direct runtimes can observe the retry.
type DeliverFunc func(ctx context.Context, timer Timer) error

// Scheduler polls a Store and delivers each due timer once.
type Scheduler struct {
	store    *Store
	deliver  DeliverFunc
	interval time.Duration
	now      func() time.Time

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	started bool
}

// NewScheduler polls store until Stop. interval zero uses one second.
func NewScheduler(store *Store, interval time.Duration, deliver DeliverFunc) *Scheduler {
	if interval <= 0 {
		interval = time.Second
	}
	return &Scheduler{store: store, deliver: deliver, interval: interval, now: time.Now}
}

// Start restores any timer left in delivering by a previous process, then
// polls until ctx ends.
func (s *Scheduler) Start(ctx context.Context) error {
	if s == nil || s.store == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.started = true
	go func() {
		defer close(s.done)
		s.recover(runCtx)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				s.Poll(runCtx)
			}
		}
	}()
	return nil
}

// Stop waits for the poll loop to exit.
func (s *Scheduler) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Poll claims timers due at or before now and delivers each one.
func (s *Scheduler) Poll(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	due, err := s.store.ClaimDue(now)
	if err != nil {
		log.Printf("follow-up claim: %v", err)
		return
	}
	for _, timer := range due {
		if ctx.Err() != nil {
			_, _ = s.store.SetStatusIf(timer.ID, StatusDelivering, StatusPending)
			return
		}
		s.fire(ctx, timer)
	}
}

func (s *Scheduler) recover(ctx context.Context) {
	for _, timer := range s.store.ListDelivering() {
		if ctx.Err() != nil {
			return
		}
		s.fire(ctx, timer)
	}
}

func (s *Scheduler) fire(ctx context.Context, timer Timer) {
	if s.deliver == nil {
		_, _ = s.store.SetStatusIf(timer.ID, StatusDelivering, StatusPending)
		log.Printf("follow-up %s for %s has no delivery path", timer.ID, timer.Agent)
		return
	}
	if err := s.deliver(ctx, timer); err != nil {
		_, _ = s.store.SetStatusIf(timer.ID, StatusDelivering, StatusPending)
		log.Printf("follow-up %s for %s: %v", timer.ID, timer.Agent, err)
		return
	}
	if _, err := s.store.SetStatusIf(timer.ID, StatusDelivering, StatusDone); err != nil {
		log.Printf("follow-up %s mark done: %v", timer.ID, err)
	}
}

// Schedule, List and Cancel are the operations the HTTP API and CLI share.
func (s *Scheduler) Schedule(agent, prompt, dedupe string, due, now time.Time) (Timer, bool, error) {
	return s.store.Schedule(agent, prompt, dedupe, due, now)
}

// List returns active timers.
func (s *Scheduler) List(agent string) []Timer {
	return s.store.List(agent)
}

// Cancel prevents delivery of a pending timer.
func (s *Scheduler) Cancel(id, agent, dedupe string) (Timer, error) {
	return s.store.Cancel(id, agent, dedupe)
}

// Close releases the Store's process-wide directory lock after the scheduler
// has stopped.
func (s *Scheduler) Close() error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.Close()
}
