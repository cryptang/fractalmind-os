// Package outbox is the optional durable queue for proactive notifications.
// Immediate replies stay on the synchronous channel path. A send enters this
// queue only when the caller opts in or the configuration's delivery mode is
// outbox. Files live under <dataDir>/outbox, which is ~/.fractalbot/outbox
// when dataDir is ~/.fractalbot.
package outbox

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// StatusPending is waiting for its not-before time and backoff.
	StatusPending = "pending"
	// StatusSending is claimed for one delivery attempt.
	StatusSending = "sending"
	// StatusSent was accepted by the channel.
	StatusSent = "sent"
	// StatusDead exhausted retries or failed permanently. The reason is LastError.
	StatusDead = "dead"

	maxTextBytes = 64 << 10
	maxDedupeLen = 200
	deadDirName  = "dead"
)

// ErrNotFound means no entry has that id.
var ErrNotFound = errors.New("outbox entry not found")

// Entry is one persisted notification. JSON names are the on-disk format.
type Entry struct {
	ID            string    `json:"id"`
	Channel       string    `json:"channel"`
	To            string    `json:"to"`
	Text          string    `json:"text,omitempty"`
	ThreadTS      string    `json:"thread_ts,omitempty"`
	Images        []string  `json:"images,omitempty"`
	ReceiverID    string    `json:"receiver_id,omitempty"`
	Agent         string    `json:"agent,omitempty"`
	DedupeKey     string    `json:"dedupe_key,omitempty"`
	Urgent        bool      `json:"urgent,omitempty"`
	Status        string    `json:"status"`
	Attempts      int       `json:"attempts"`
	NextAttemptAt time.Time `json:"next_attempt_at,omitempty"`
	NotBefore     time.Time `json:"not_before,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	SentAt        time.Time `json:"sent_at,omitempty"`
	DeadAt        time.Time `json:"dead_at,omitempty"`
}

// Message is a new notification. NotBefore is when quiet hours release it;
// the zero time sends on the next poll. Urgent is recorded on the entry and
// does not change NotBefore by itself: the caller leaves NotBefore zero.
type Message struct {
	Channel    string
	To         string
	Text       string
	ThreadTS   string
	Images     []string
	ReceiverID string
	Agent      string
	DedupeKey  string
	Urgent     bool
	NotBefore  time.Time
}

// Store is the atomic directory of outbox files.
type Store struct {
	dir     string
	mu      sync.Mutex
	entries map[string]Entry
}

// Open creates dir and loads every entry. A file that is not valid JSON or
// disagrees with its name fails the open, so a restart cannot drop one.
// Entries left in sending by a crash return to pending and are retried.
func Open(dir string) (*Store, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("outbox directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create outbox directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secure outbox directory: %w", err)
	}
	s := &Store{dir: dir, entries: map[string]Entry{}}
	if err := s.loadDir(dir, false); err != nil {
		return nil, err
	}
	deadDir := filepath.Join(dir, deadDirName)
	if st, err := os.Stat(deadDir); err == nil && st.IsDir() {
		if err := s.loadDir(deadDir, true); err != nil {
			return nil, err
		}
	}
	for id, entry := range s.entries {
		if entry.Status != StatusSending {
			continue
		}
		// The channel may already have accepted this attempt. Delivery is
		// at-least-once across a crash; dedupe_key still blocks a second enqueue.
		entry.Status = StatusPending
		if err := s.writeRootLocked(entry); err != nil {
			return nil, err
		}
		s.entries[id] = entry
	}
	return s, nil
}

// Enqueue persists a pending entry. A dedupe key that already belongs to any
// entry, including one already sent or dead, returns that entry and does not
// create another, so the channel is not asked to deliver the same key twice.
func (s *Store) Enqueue(msg Message, now time.Time) (Entry, bool, error) {
	msg.Channel = strings.ToLower(strings.TrimSpace(msg.Channel))
	msg.To = strings.TrimSpace(msg.To)
	msg.Text = strings.TrimSpace(msg.Text)
	msg.ThreadTS = strings.TrimSpace(msg.ThreadTS)
	msg.ReceiverID = strings.TrimSpace(msg.ReceiverID)
	msg.Agent = strings.TrimSpace(msg.Agent)
	msg.DedupeKey = strings.TrimSpace(msg.DedupeKey)
	images := make([]string, 0, len(msg.Images))
	for _, image := range msg.Images {
		if trimmed := strings.TrimSpace(image); trimmed != "" {
			images = append(images, trimmed)
		}
	}
	msg.Images = images
	if err := validateMessage(msg); err != nil {
		return Entry{}, false, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if msg.DedupeKey != "" {
		if existing, ok := s.findDedupeLocked(msg.DedupeKey); ok {
			return existing, true, nil
		}
	}
	id, err := newID()
	if err != nil {
		return Entry{}, false, err
	}
	entry := Entry{
		ID:            id,
		Channel:       msg.Channel,
		To:            msg.To,
		Text:          msg.Text,
		ThreadTS:      msg.ThreadTS,
		Images:        msg.Images,
		ReceiverID:    msg.ReceiverID,
		Agent:         msg.Agent,
		DedupeKey:     msg.DedupeKey,
		Urgent:        msg.Urgent,
		Status:        StatusPending,
		NextAttemptAt: now,
		NotBefore:     msg.NotBefore.UTC(),
		CreatedAt:     now,
	}
	if msg.NotBefore.IsZero() {
		entry.NotBefore = time.Time{}
	}
	if err := s.writeRootLocked(entry); err != nil {
		return Entry{}, false, err
	}
	s.entries[id] = entry
	return entry, false, nil
}

// Get returns a copy of one entry.
func (s *Store) Get(id string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[strings.TrimSpace(id)]
	if !ok {
		return Entry{}, ErrNotFound
	}
	return entry, nil
}

// ClaimDue marks every pending entry that may be sent at now as sending, in
// created_at order, and returns those copies. The status is durable before
// this returns, so a crash retries instead of losing the entry.
func (s *Store) ClaimDue(now time.Time) ([]Entry, error) {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.entries))
	for id := range s.entries {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := s.entries[ids[i]], s.entries[ids[j]]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
	var out []Entry
	for _, id := range ids {
		entry := s.entries[id]
		if !dueLocked(entry, now) {
			continue
		}
		entry.Status = StatusSending
		if err := s.writeRootLocked(entry); err != nil {
			return out, err
		}
		s.entries[id] = entry
		out = append(out, entry)
	}
	return out, nil
}

// MarkSent records that the channel accepted the entry. The entry must be sending.
func (s *Store) MarkSent(id string, now time.Time) (Entry, error) {
	return s.finishLocked(id, StatusSent, "", time.Time{}, now)
}

// ScheduleRetry returns a sending entry to pending after a retryable failure.
func (s *Store) ScheduleRetry(id, reason string, next, now time.Time) (Entry, error) {
	if next.IsZero() {
		return Entry{}, errors.New("next attempt time is required")
	}
	return s.finishLocked(id, StatusPending, reason, next.UTC(), now)
}

// MarkDead archives a sending entry and records why it will not be retried.
func (s *Store) MarkDead(id, reason string, now time.Time) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "delivery failed"
	}
	return s.finishLocked(id, StatusDead, reason, time.Time{}, now)
}

func (s *Store) finishLocked(id, status, reason string, next, now time.Time) (Entry, error) {
	id = strings.TrimSpace(id)
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok {
		return Entry{}, ErrNotFound
	}
	if entry.Status != StatusSending {
		return Entry{}, fmt.Errorf("outbox entry %s is %s", id, entry.Status)
	}
	switch status {
	case StatusSent:
		entry.Status = StatusSent
		entry.SentAt = now
		entry.LastError = ""
	case StatusPending:
		entry.Status = StatusPending
		entry.Attempts++
		entry.NextAttemptAt = next
		entry.LastError = reason
	case StatusDead:
		entry.Status = StatusDead
		entry.Attempts++
		entry.LastError = reason
		entry.DeadAt = now
	default:
		return Entry{}, fmt.Errorf("unsupported status %q", status)
	}
	if status == StatusDead {
		if err := s.archiveLocked(entry); err != nil {
			return Entry{}, err
		}
	} else if err := s.writeRootLocked(entry); err != nil {
		return Entry{}, err
	}
	s.entries[id] = entry
	return entry, nil
}

func dueLocked(entry Entry, now time.Time) bool {
	if entry.Status != StatusPending {
		return false
	}
	if !entry.NotBefore.IsZero() && entry.NotBefore.After(now) {
		return false
	}
	if !entry.NextAttemptAt.IsZero() && entry.NextAttemptAt.After(now) {
		return false
	}
	return true
}

func (s *Store) findDedupeLocked(dedupe string) (Entry, bool) {
	var found Entry
	ok := false
	rank := func(status string) int {
		switch status {
		case StatusSent:
			return 4
		case StatusSending:
			return 3
		case StatusPending:
			return 2
		case StatusDead:
			return 1
		default:
			return 0
		}
	}
	for _, entry := range s.entries {
		if entry.DedupeKey != dedupe {
			continue
		}
		if !ok || rank(entry.Status) > rank(found.Status) || (entry.Status == found.Status && entry.ID < found.ID) {
			found = entry
			ok = true
		}
	}
	return found, ok
}

func (s *Store) loadDir(dir string, dead bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read outbox directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
			continue
		}
		path := filepath.Join(dir, name)
		loaded, err := readEntryFile(path)
		if err != nil {
			return fmt.Errorf("load outbox %s: %w", name, err)
		}
		id := strings.TrimSuffix(name, ".json")
		if loaded.ID != id {
			return fmt.Errorf("load outbox %s: id %q does not match file name", name, loaded.ID)
		}
		if err := validateEntry(loaded); err != nil {
			return fmt.Errorf("load outbox %s: %w", name, err)
		}
		if dead && loaded.Status != StatusDead {
			return fmt.Errorf("load outbox %s: archived entry is %s", name, loaded.Status)
		}
		if prev, ok := s.entries[loaded.ID]; ok {
			if prev.Status == StatusDead && loaded.Status == StatusDead {
				continue
			}
			return fmt.Errorf("load outbox %s: duplicate id", name)
		}
		s.entries[loaded.ID] = loaded
	}
	return nil
}

func (s *Store) writeRootLocked(entry Entry) error {
	return writeEntryFile(filepath.Join(s.dir, entry.ID+".json"), entry)
}

func (s *Store) archiveLocked(entry Entry) error {
	deadDir := filepath.Join(s.dir, deadDirName)
	if err := os.MkdirAll(deadDir, 0o700); err != nil {
		return fmt.Errorf("create outbox archive: %w", err)
	}
	if err := os.Chmod(deadDir, 0o700); err != nil {
		return fmt.Errorf("secure outbox archive: %w", err)
	}
	// The dead status is durable in the live file first. A crash before the
	// move retries nothing, because Open keeps a dead entry dead.
	if err := s.writeRootLocked(entry); err != nil {
		return err
	}
	if err := writeEntryFile(filepath.Join(deadDir, entry.ID+".json"), entry); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.dir, entry.ID+".json")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("archive outbox entry: %w", err)
	}
	return nil
}

func writeEntryFile(final string, entry Entry) error {
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return fmt.Errorf("encode outbox entry: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(final)
	base := filepath.Base(final)
	tmp, err := os.CreateTemp(dir, "."+base+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create outbox temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set outbox permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write outbox entry: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync outbox entry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close outbox entry: %w", err)
	}
	if err := os.Rename(tmpPath, final); err != nil {
		return fmt.Errorf("commit outbox entry: %w", err)
	}
	return nil
}

func readEntryFile(path string) (Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, err
	}
	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func validateMessage(msg Message) error {
	if msg.Channel == "" || strings.ContainsAny(msg.Channel, " \t\r\n") {
		return errors.New("channel is required")
	}
	if msg.To == "" {
		return errors.New("to is required")
	}
	if msg.Text == "" && len(msg.Images) == 0 {
		return errors.New("text or images is required")
	}
	if len(msg.Text) > maxTextBytes {
		return fmt.Errorf("text exceeds %d bytes", maxTextBytes)
	}
	if msg.DedupeKey != "" && (len(msg.DedupeKey) > maxDedupeLen || strings.ContainsAny(msg.DedupeKey, "\r\n")) {
		return errors.New("dedupe_key is invalid")
	}
	if msg.Agent != "" && (strings.ContainsAny(msg.Agent, `/\`) || len(msg.Agent) > 128) {
		return errors.New("agent is invalid")
	}
	return nil
}

func validateEntry(entry Entry) error {
	switch entry.Status {
	case StatusPending, StatusSending, StatusSent, StatusDead:
	default:
		return fmt.Errorf("status %q is unknown", entry.Status)
	}
	if entry.CreatedAt.IsZero() {
		return errors.New("created_at is required")
	}
	if len(entry.ID) != 32 || strings.Trim(entry.ID, "0123456789abcdef") != "" {
		return errors.New("id is invalid")
	}
	return validateMessage(Message{
		Channel:   entry.Channel,
		To:        entry.To,
		Text:      entry.Text,
		Images:    entry.Images,
		Agent:     entry.Agent,
		DedupeKey: entry.DedupeKey,
	})
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate outbox id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
