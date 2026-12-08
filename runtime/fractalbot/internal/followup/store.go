// Package followup stores one-shot agent follow-up timers outside the inbox
// and fires each of them once through a caller-supplied delivery function.
// Delivery is not implemented here: the gateway passes the router's existing
// runtime path, so inbox relays and every other runtime stay the consumers.
package followup

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// StatusPending is waiting for due_at.
	StatusPending = "pending"
	// StatusDelivering is claimed for delivery and not yet marked done.
	StatusDelivering = "delivering"
	// StatusDone was handed to the runtime exactly once.
	StatusDone = "done"
	// StatusCancelled will not be delivered.
	StatusCancelled = "cancelled"

	maxPromptBytes    = 64 << 10
	maxDelay          = 366 * 24 * time.Hour
	maxTerminalTimers = 500
)

// ErrNotFound means no timer matches the id or dedupe key.
var ErrNotFound = errors.New("timer not found")

// ErrNotPending means the timer exists but can no longer be cancelled.
var ErrNotPending = errors.New("timer is not pending")

// Timer is one persisted follow-up. JSON field names are the on-disk format.
type Timer struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	DueAt     time.Time `json:"due_at"`
	Prompt    string    `json:"prompt"`
	DedupeKey string    `json:"dedupe_key,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// Store is the atomic directory of timer files at <dataDir>/timers.
type Store struct {
	dir      string
	mu       sync.Mutex
	timers   map[string]Timer
	lockFile *os.File
}

// Open creates dir, acquires its process-wide lock, and loads every timer.
// A single corrupt file is quarantined rather than preventing a restart.
func Open(dir string) (*Store, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("timer directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create timer directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secure timer directory: %w", err)
	}
	lockFile, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open timer lock: %w", err)
	}
	if err := lockFile.Chmod(0o600); err != nil {
		_ = lockFile.Close()
		return nil, fmt.Errorf("secure timer lock: %w", err)
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lockFile.Close()
		return nil, fmt.Errorf("timer directory is already in use: %w", err)
	}
	s := &Store{dir: dir, timers: map[string]Timer{}, lockFile: lockFile}
	entries, err := os.ReadDir(dir)
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("read timer directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
			continue
		}
		timer, err := readTimerFile(filepath.Join(dir, name))
		if err != nil {
			if quarantineErr := s.quarantine(name, err); quarantineErr != nil {
				_ = s.Close()
				return nil, fmt.Errorf("quarantine corrupt timer %s: %w", name, quarantineErr)
			}
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if timer.ID != id {
			if quarantineErr := s.quarantine(name, fmt.Errorf("id %q does not match file name", timer.ID)); quarantineErr != nil {
				_ = s.Close()
				return nil, fmt.Errorf("quarantine corrupt timer %s: %w", name, quarantineErr)
			}
			continue
		}
		if err := validateTimer(timer); err != nil {
			if quarantineErr := s.quarantine(name, err); quarantineErr != nil {
				_ = s.Close()
				return nil, fmt.Errorf("quarantine corrupt timer %s: %w", name, quarantineErr)
			}
			continue
		}
		s.timers[timer.ID] = timer
	}
	if err := s.pruneTerminalLocked(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the process-wide timer directory lock. It is safe to call
// repeatedly and must be called when the gateway stops.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lockFile == nil {
		return nil
	}
	file := s.lockFile
	s.lockFile = nil
	unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	closeErr := file.Close()
	if unlockErr != nil {
		return fmt.Errorf("release timer lock: %w", unlockErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close timer lock: %w", closeErr)
	}
	return nil
}

// Schedule persists a pending timer. A non-empty dedupe key that already
// belongs to a pending or delivering timer returns that timer and deduped.
func (s *Store) Schedule(agent, prompt, dedupe string, due, now time.Time) (Timer, bool, error) {
	agent = strings.TrimSpace(agent)
	prompt = strings.TrimSpace(prompt)
	dedupe = strings.TrimSpace(dedupe)
	if err := validateFields(agent, prompt, dedupe); err != nil {
		return Timer{}, false, err
	}
	if due.IsZero() {
		return Timer{}, false, errors.New("due_at is required")
	}
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if dedupe != "" {
		if existing, ok := s.findDedupeLocked(agent, dedupe); ok {
			return existing, true, nil
		}
	}
	id, err := newID()
	if err != nil {
		return Timer{}, false, err
	}
	timer := Timer{
		ID:        id,
		Agent:     agent,
		DueAt:     due.UTC(),
		Prompt:    prompt,
		DedupeKey: dedupe,
		Status:    StatusPending,
		CreatedAt: now.UTC(),
	}
	if err := s.writeLocked(timer); err != nil {
		return Timer{}, false, err
	}
	s.timers[timer.ID] = timer
	return timer, false, nil
}

// List returns pending and delivering timers, optionally for one agent,
// ordered by due_at then id.
func (s *Store) List(agent string) []Timer {
	agent = strings.TrimSpace(agent)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Timer, 0, len(s.timers))
	for _, timer := range s.timers {
		if timer.Status != StatusPending && timer.Status != StatusDelivering {
			continue
		}
		if agent != "" && timer.Agent != agent {
			continue
		}
		out = append(out, timer)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].DueAt.Equal(out[j].DueAt) {
			return out[i].DueAt.Before(out[j].DueAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns a copy of one timer.
func (s *Store) Get(id string) (Timer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	timer, ok := s.timers[strings.TrimSpace(id)]
	if !ok {
		return Timer{}, ErrNotFound
	}
	return timer, nil
}

// Cancel marks a pending timer cancelled. Pass id or dedupe, not both empty.
// A dedupe key is scoped to an agent, so agent is required for that form.
func (s *Store) Cancel(id, agent, dedupe string) (Timer, error) {
	id = strings.TrimSpace(id)
	agent = strings.TrimSpace(agent)
	dedupe = strings.TrimSpace(dedupe)
	if id == "" && dedupe == "" {
		return Timer{}, errors.New("id or dedupe_key is required")
	}
	if id != "" && dedupe != "" {
		return Timer{}, errors.New("pass only one of id or dedupe_key")
	}
	if dedupe != "" && agent == "" {
		return Timer{}, errors.New("agent is required with dedupe_key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		timer, ok := s.timers[id]
		if !ok {
			return Timer{}, ErrNotFound
		}
		return s.cancelLocked(timer)
	}
	timer, ok := s.findDedupeLocked(agent, dedupe)
	if !ok {
		return Timer{}, ErrNotFound
	}
	return s.cancelLocked(timer)
}

// ClaimDue moves every pending timer at or before now to delivering and
// returns those copies. A crash after this leaves them delivering so the
// next start retries the runtime write.
func (s *Store) ClaimDue(now time.Time) ([]Timer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.timers))
	for id := range s.timers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []Timer
	for _, id := range ids {
		timer := s.timers[id]
		if timer.Status != StatusPending || timer.DueAt.After(now) {
			continue
		}
		timer.Status = StatusDelivering
		if err := s.writeLocked(timer); err != nil {
			return out, err
		}
		s.timers[id] = timer
		out = append(out, timer)
	}
	return out, nil
}

// ListDelivering returns timers claimed but not yet marked done.
func (s *Store) ListDelivering() []Timer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Timer
	for _, timer := range s.timers {
		if timer.Status == StatusDelivering {
			out = append(out, timer)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SetStatusIf writes to only when the timer is currently from.
func (s *Store) SetStatusIf(id, from, to string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	timer, ok := s.timers[id]
	if !ok {
		return false, ErrNotFound
	}
	if timer.Status != from {
		return false, nil
	}
	timer.Status = to
	if err := s.writeLocked(timer); err != nil {
		return false, err
	}
	s.timers[id] = timer
	if to == StatusDone || to == StatusCancelled {
		if err := s.pruneTerminalLocked(); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *Store) cancelLocked(timer Timer) (Timer, error) {
	if timer.Status != StatusPending {
		return Timer{}, fmt.Errorf("%w: %s is %s", ErrNotPending, timer.ID, timer.Status)
	}
	timer.Status = StatusCancelled
	if err := s.writeLocked(timer); err != nil {
		return Timer{}, err
	}
	s.timers[timer.ID] = timer
	if err := s.pruneTerminalLocked(); err != nil {
		return Timer{}, err
	}
	return timer, nil
}

func (s *Store) findDedupeLocked(agent, dedupe string) (Timer, bool) {
	var found Timer
	ok := false
	for _, timer := range s.timers {
		if timer.Agent != agent || timer.DedupeKey != dedupe {
			continue
		}
		if timer.Status != StatusPending && timer.Status != StatusDelivering {
			continue
		}
		if !ok || timer.ID < found.ID {
			found = timer
			ok = true
		}
	}
	return found, ok
}

func (s *Store) writeLocked(timer Timer) error {
	data, err := json.MarshalIndent(timer, "", "  ")
	if err != nil {
		return fmt.Errorf("encode timer: %w", err)
	}
	data = append(data, '\n')
	final := filepath.Join(s.dir, timer.ID+".json")
	tmp, err := os.CreateTemp(s.dir, "."+timer.ID+".json-*.tmp")
	if err != nil {
		return fmt.Errorf("create timer temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set timer permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write timer: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync timer: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close timer: %w", err)
	}
	if err := os.Rename(tmpPath, final); err != nil {
		return fmt.Errorf("commit timer: %w", err)
	}
	if err := syncDirectory(s.dir); err != nil {
		return fmt.Errorf("sync timer directory: %w", err)
	}
	return nil
}

func (s *Store) quarantine(name string, reason error) error {
	corruptDir := filepath.Join(s.dir, "corrupt")
	if err := os.MkdirAll(corruptDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(corruptDir, 0o700); err != nil {
		return err
	}
	destination := filepath.Join(corruptDir, name)
	if _, err := os.Lstat(destination); err == nil {
		destination = filepath.Join(corruptDir, fmt.Sprintf("%d-%s", time.Now().UTC().UnixNano(), name))
	}
	if err := os.Rename(filepath.Join(s.dir, name), destination); err != nil {
		return err
	}
	if err := syncDirectory(s.dir); err != nil {
		return err
	}
	if err := syncDirectory(corruptDir); err != nil {
		return err
	}
	log.Printf("follow-up timer %s quarantined: %v", name, reason)
	return nil
}

func (s *Store) pruneTerminalLocked() error {
	terminal := make([]Timer, 0)
	for _, timer := range s.timers {
		if timer.Status == StatusDone || timer.Status == StatusCancelled {
			terminal = append(terminal, timer)
		}
	}
	if len(terminal) <= maxTerminalTimers {
		return nil
	}
	sort.Slice(terminal, func(i, j int) bool {
		if !terminal[i].CreatedAt.Equal(terminal[j].CreatedAt) {
			return terminal[i].CreatedAt.After(terminal[j].CreatedAt)
		}
		return terminal[i].ID > terminal[j].ID
	})
	for _, timer := range terminal[maxTerminalTimers:] {
		if err := os.Remove(filepath.Join(s.dir, timer.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove terminal timer %s: %w", timer.ID, err)
		}
		delete(s.timers, timer.ID)
	}
	return syncDirectory(s.dir)
}

func syncDirectory(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := file.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	return nil
}

func readTimerFile(path string) (Timer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Timer{}, err
	}
	var timer Timer
	if err := json.Unmarshal(data, &timer); err != nil {
		return Timer{}, err
	}
	return timer, nil
}

func validateTimer(timer Timer) error {
	switch timer.Status {
	case StatusPending, StatusDelivering, StatusDone, StatusCancelled:
	default:
		return fmt.Errorf("status %q is unknown", timer.Status)
	}
	if timer.DueAt.IsZero() || timer.CreatedAt.IsZero() {
		return errors.New("due_at and created_at are required")
	}
	return validateFields(timer.Agent, timer.Prompt, timer.DedupeKey)
}

func validateFields(agent, prompt, dedupe string) error {
	if agent == "" || strings.ContainsAny(agent, `/\`) || len(agent) > 128 {
		return errors.New("agent is required")
	}
	if prompt == "" {
		return errors.New("prompt is required")
	}
	if len(prompt) > maxPromptBytes {
		return fmt.Errorf("prompt exceeds %d bytes", maxPromptBytes)
	}
	if dedupe != "" && (len(dedupe) > 200 || strings.ContainsAny(dedupe, "\r\n")) {
		return errors.New("dedupe_key is invalid")
	}
	return nil
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate timer id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// ParseWhen resolves delay (Go duration, for example 2h) or at (RFC3339).
// Exactly one must be set. A past at is allowed and fires on the next poll.
func ParseWhen(delay, at string, now time.Time) (time.Time, error) {
	delay = strings.TrimSpace(delay)
	at = strings.TrimSpace(at)
	switch {
	case delay == "" && at == "":
		return time.Time{}, errors.New("delay or at is required")
	case delay != "" && at != "":
		return time.Time{}, errors.New("pass only one of delay or at")
	case delay != "":
		d, err := time.ParseDuration(delay)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid delay %q: %w", delay, err)
		}
		if d <= 0 {
			return time.Time{}, errors.New("delay must be greater than zero")
		}
		if d > maxDelay {
			return time.Time{}, errors.New("delay must be at most 366 days")
		}
		if now.IsZero() {
			now = time.Now()
		}
		return now.Add(d).UTC(), nil
	default:
		parsed, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid at %q: %w", at, err)
		}
		return parsed.UTC(), nil
	}
}
