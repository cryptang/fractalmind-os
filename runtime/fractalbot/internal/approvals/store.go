// Package approvals stores deferred human approval decisions.  It deliberately
// contains no policy or command execution: callers decide what a decision
// means, while this package only persists and routes the human response.
package approvals

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	StatusExpired  = "expired"
)

// Approval is the durable state for one request.  Times are RFC3339 UTC so
// an approval can be resumed safely by a new gateway process.
type Approval struct {
	ApprovalID string `json:"approval_id"`
	Agent      string `json:"agent"`
	Channel    string `json:"channel"`
	ChatID     string `json:"chat_id"`
	// ReceiverID is the Feishu App ID selected for a card. It keeps named
	// Feishu identities stable from the request through the callback.
	ReceiverID string `json:"receiver_id,omitempty"`
	Summary    string `json:"summary"`
	Status     string `json:"status"`
	Actor      string `json:"actor,omitempty"`
	CreatedAt  string `json:"created_at"`
	ExpiresAt  string `json:"expires_at"`
	MessageID  string `json:"message_id,omitempty"`
	// EventWritten is an internal delivery receipt. It is intentionally kept
	// on disk so a second button callback after a restart cannot enqueue a
	// second result event.
	EventWritten bool `json:"event_written,omitempty"`
}

func (a Approval) Expired(now time.Time) bool {
	if a.Status != StatusPending {
		return false
	}
	expires, err := time.Parse(time.RFC3339Nano, a.ExpiresAt)
	return err == nil && !now.Before(expires)
}

// Store keeps every approval as a small, owner-only JSON document.  A process
// mutex protects concurrent HTTP and channel callbacks; atomic rename protects
// the on-disk state across a process restart.
type Store struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

func NewStore(dir string) *Store {
	return &Store{dir: strings.TrimSpace(dir), now: time.Now}
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) Create(agent, channel, chatID, receiverID, summary string, expiresAt time.Time) (Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(agent) == "" || strings.TrimSpace(channel) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(summary) == "" {
		return Approval{}, errors.New("agent, channel, chat_id and summary are required")
	}
	if expiresAt.IsZero() || !expiresAt.After(s.now()) {
		return Approval{}, errors.New("expires_at must be in the future")
	}
	id, err := newID()
	if err != nil {
		return Approval{}, err
	}
	now := s.now().UTC()
	a := Approval{
		ApprovalID: id,
		Agent:      strings.TrimSpace(agent),
		Channel:    strings.ToLower(strings.TrimSpace(channel)),
		ChatID:     strings.TrimSpace(chatID),
		ReceiverID: strings.TrimSpace(receiverID),
		Summary:    strings.TrimSpace(summary),
		Status:     StatusPending,
		CreatedAt:  now.Format(time.RFC3339Nano),
		ExpiresAt:  expiresAt.UTC().Format(time.RFC3339Nano),
	}
	if err := s.writeLocked(a); err != nil {
		return Approval{}, err
	}
	return a, nil
}

func (s *Store) Get(id string) (Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked(id)
}

// SetMessageID records the platform's message ID after its card is sent.
func (s *Store) SetMessageID(id, messageID string) (Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.readLocked(id)
	if err != nil {
		return Approval{}, err
	}
	messageID = strings.TrimSpace(messageID)
	if a.Status != StatusPending {
		return a, errors.New("approval is no longer pending")
	}
	if messageID == "" {
		return a, errors.New("message_id is required")
	}
	if a.MessageID != "" && a.MessageID != messageID {
		return a, errors.New("approval message_id is already set")
	}
	a.MessageID = messageID
	return a, s.writeLocked(a)
}

// Decide makes a pending approval terminal.  It returns changed=false for an
// already decided request, which is the idempotency boundary for a repeated
// channel callback.  Expiry is persisted as a terminal state too.
func (s *Store) Decide(id, decision, actor string) (a Approval, changed bool, err error) {
	return s.DecideAt(id, decision, actor, s.now().UTC())
}

// DecideAt is Decide with an explicit clock, used by the gateway so expiry is
// evaluated consistently with the callback it is handling.
func (s *Store) DecideAt(id, decision, actor string, now time.Time) (a Approval, changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err = s.readLocked(id)
	if err != nil {
		return Approval{}, false, err
	}
	if a.Expired(now.UTC()) {
		a.Status = StatusExpired
		if err := s.writeLocked(a); err != nil {
			return Approval{}, false, err
		}
		return a, false, nil
	}
	if a.Status != StatusPending {
		return a, false, nil
	}
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case StatusApproved, StatusRejected:
		a.Status = strings.ToLower(strings.TrimSpace(decision))
	default:
		return Approval{}, false, errors.New("decision must be approved or rejected")
	}
	a.Actor = strings.TrimSpace(actor)
	if err := s.writeLocked(a); err != nil {
		return Approval{}, false, err
	}
	return a, true, nil
}

// MarkEventWritten stores the durable result-event receipt after WriteInbox
// succeeds (or after a prior event is found in inbox/done on recovery).
func (s *Store) MarkEventWritten(id string) (Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.readLocked(id)
	if err != nil {
		return Approval{}, err
	}
	if a.EventWritten {
		return a, nil
	}
	a.EventWritten = true
	return a, s.writeLocked(a)
}

func (s *Store) readLocked(id string) (Approval, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\\`) {
		return Approval{}, errors.New("invalid approval_id")
	}
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Approval{}, fmt.Errorf("approval %q not found", id)
		}
		return Approval{}, fmt.Errorf("read approval: %w", err)
	}
	var a Approval
	if err := json.Unmarshal(data, &a); err != nil {
		return Approval{}, fmt.Errorf("decode approval: %w", err)
	}
	if a.ApprovalID != id {
		return Approval{}, errors.New("approval file identity mismatch")
	}
	return a, nil
}

func (s *Store) writeLocked(a Approval) error {
	if s.dir == "" {
		return errors.New("approval directory is required")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create approval directory: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".approval-*.tmp")
	if err != nil {
		return fmt.Errorf("create approval temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure approval temp file: %w", err)
	}
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(a); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("encode approval: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync approval temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close approval temp file: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(s.dir, a.ApprovalID+".json")); err != nil {
		return fmt.Errorf("commit approval: %w", err)
	}
	return nil
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate approval ID: %w", err)
	}
	return "apr_" + hex.EncodeToString(buf), nil
}
