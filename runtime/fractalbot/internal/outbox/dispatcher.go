package outbox

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"
)

const defaultInterval = time.Second

// DeliverFunc hands one claimed entry to the channel. A nil error means the
// channel accepted it. The dispatcher does not rewrite the text. Delivery is
// at-least-once: a crash after a channel accepts a message but before MarkSent
// reaches disk can replay that entry after restart.
type DeliverFunc func(ctx context.Context, entry Entry) error

// Settings tune retries. Zero values use the channel worker's backoff: 5
// attempts, 500ms base, 8s cap, polling once a second.
type Settings struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Interval    time.Duration
	Now         func() time.Time
}

// Dispatcher polls the store and delivers due entries in created order.
type Dispatcher struct {
	store    *Store
	deliver  DeliverFunc
	attempts int
	base     time.Duration
	maxDelay time.Duration
	interval time.Duration

	mu      sync.Mutex
	now     func() time.Time
	cancel  context.CancelFunc
	done    chan struct{}
	started bool
}

// NewDispatcher binds a store to a delivery function. deliver is required.
func NewDispatcher(store *Store, deliver DeliverFunc, settings Settings) *Dispatcher {
	d := &Dispatcher{
		store:    store,
		deliver:  deliver,
		attempts: settings.MaxAttempts,
		base:     settings.BaseDelay,
		maxDelay: settings.MaxDelay,
		interval: settings.Interval,
		now:      settings.Now,
	}
	if d.attempts <= 0 {
		d.attempts = 5
	}
	if d.base <= 0 {
		d.base = 500 * time.Millisecond
	}
	if d.maxDelay <= 0 {
		d.maxDelay = 8 * time.Second
	}
	if d.maxDelay < d.base {
		d.maxDelay = d.base
	}
	if d.interval <= 0 {
		d.interval = defaultInterval
	}
	if d.now == nil {
		d.now = time.Now
	}
	return d
}

// SetClock replaces the clock used for due checks and backoff. Tests advance
// quiet hours and retry delays without sleeping.
func (d *Dispatcher) SetClock(now func() time.Time) {
	if d == nil || now == nil {
		return
	}
	d.mu.Lock()
	d.now = now
	d.mu.Unlock()
}

// Start polls until ctx ends. Pending entries saved by a previous process are
// claimed on the first tick. Start is safe to call once.
func (d *Dispatcher) Start(ctx context.Context) error {
	if d == nil || d.store == nil || d.deliver == nil {
		return nil
	}
	d.mu.Lock()
	if d.started {
		d.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	d.cancel = cancel
	d.done = make(chan struct{})
	d.started = true
	done := d.done
	interval := d.interval
	d.mu.Unlock()

	go func() {
		defer close(done)
		d.tick(runCtx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				d.tick(runCtx)
			}
		}
	}()
	return nil
}

// Stop waits for the poll loop to finish. An in-flight delivery uses the
// cancelled context and stays sending so the next start can retry it.
func (d *Dispatcher) Stop(ctx context.Context) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	if !d.started {
		d.mu.Unlock()
		return nil
	}
	cancel := d.cancel
	done := d.done
	d.started = false
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Tick delivers every entry that is due at the dispatcher's clock.
func (d *Dispatcher) Tick(ctx context.Context) error {
	if d == nil || d.store == nil || d.deliver == nil {
		return nil
	}
	return d.tick(ctx)
}

func (d *Dispatcher) tick(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	due, err := d.store.ClaimDue(d.clock())
	if err != nil {
		return err
	}
	for _, entry := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sendErr := d.deliver(ctx, entry)
		if sendErr == nil {
			if _, err := d.store.MarkSent(entry.ID, d.clock()); err != nil {
				return err
			}
			continue
		}
		if errors.Is(sendErr, context.Canceled) || errors.Is(sendErr, context.DeadlineExceeded) {
			// Shutdown or the caller's deadline, not a channel failure. Leave
			// the entry sending so the next process retries without burning an attempt.
			return sendErr
		}
		now := d.clock()
		reason := strings.TrimSpace(sendErr.Error())
		failures := entry.Attempts + 1
		if !Retryable(sendErr) || failures >= d.attempts {
			if _, err := d.store.MarkDead(entry.ID, reason, now); err != nil {
				return err
			}
			log.Printf("outbox: dead-letter %s on %s after %d attempt(s): %s", entry.ID, entry.Channel, failures, reason)
			continue
		}
		next := now.Add(Backoff(failures, d.base, d.maxDelay))
		if _, err := d.store.ScheduleRetry(entry.ID, reason, next, now); err != nil {
			return err
		}
		log.Printf("outbox: retry %s on %s in %s (attempt %d/%d): %s", entry.ID, entry.Channel, next.Sub(now).Round(time.Millisecond), failures, d.attempts, reason)
	}
	return nil
}

func (d *Dispatcher) clock() time.Time {
	d.mu.Lock()
	now := d.now
	d.mu.Unlock()
	if now == nil {
		return time.Now()
	}
	return now()
}

// Backoff is base * 2^(failures-1), capped at max. The first failure waits base.
func Backoff(failures int, base, max time.Duration) time.Duration {
	if failures < 1 {
		failures = 1
	}
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	if max < base {
		max = base
	}
	delay := base
	for i := 1; i < failures; i++ {
		if delay > max/2 {
			return max
		}
		delay *= 2
	}
	if delay > max {
		return max
	}
	return delay
}

// Retryable reports whether a channel error is worth another attempt.
// HTTP 5xx and network failures are retryable. Permanent client errors are not.
// Context cancellation is not a channel failure.
func Retryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, pattern := range []string{
		"502", "503", "504", "500",
		"timeout", "timed out", "i/o timeout",
		"connection refused", "connection reset", "broken pipe",
		"eof", "temporary", "unavailable", "network",
	} {
		if strings.Contains(msg, pattern) {
			return true
		}
	}
	for _, pattern := range []string{
		"unauthorized", "forbidden", "invalid", "not found", "not configured",
		"not running", "bad request",
	} {
		if strings.Contains(msg, pattern) {
			return false
		}
	}
	return true
}
