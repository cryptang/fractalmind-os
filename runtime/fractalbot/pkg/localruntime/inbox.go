package localruntime

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// InboxVersion is the on-disk envelope version this package writes.
const InboxVersion = 1

// MaxInboxFileBytes is the largest envelope file a consumer accepts.
const MaxInboxFileBytes = 4 << 20

// Envelope is a delivery's routing context. Field names are part of the inbox
// protocol.
type Envelope struct {
	ID            string       `json:"id"`
	MessageID     string       `json:"message_id,omitempty"`
	ReceivedAt    string       `json:"received_at"`
	Source        string       `json:"source,omitempty"` // "heartbeat" for schedules
	JobID         string       `json:"job_id,omitempty"`
	RunID         string       `json:"run_id,omitempty"`
	ScheduledAt   string       `json:"scheduled_at,omitempty"`
	ExpiresAt     string       `json:"expires_at,omitempty"`
	CoalesceKey   string       `json:"coalesce_key,omitempty"`
	Channel       string       `json:"channel"`
	ChatID        string       `json:"chat_id,omitempty"`
	ThreadTS      string       `json:"thread_ts,omitempty"`
	ThreadID      string       `json:"thread_id,omitempty"`
	UserID        string       `json:"user_id,omitempty"`
	Username      string       `json:"username,omitempty"`
	SelectedAgent string       `json:"selected_agent"`
	Text          string       `json:"text"`
	BodyMode      string       `json:"body_mode,omitempty"`
	BodyFile      string       `json:"body_file,omitempty"`
	Attachments   []Attachment `json:"attachments,omitempty"`
}

// Attachment is a file that came with a message.
type Attachment struct {
	Type     string `json:"type"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Channel  string `json:"channel"`
	MimeType string `json:"mimeType,omitempty"`
}

// inboxFile is one envelope file.
type inboxFile struct {
	Version  int      `json:"version"`
	Envelope Envelope `json:"envelope"`
	Prompt   string   `json:"prompt"`
}

// inboxFileName names an envelope file. Requests with a coalesce key share one
// name, so a newer wakeup replaces one still waiting instead of piling up.
func inboxFileName(env Envelope) string { return InboxFileName(env) }

// InboxFileName returns the committed filename for an envelope. A caller that
// uses CoalesceKey can use this to recover a prior atomic enqueue without
// producing a duplicate event after a process restart.
func InboxFileName(env Envelope) string {
	if key := strings.TrimSpace(env.CoalesceKey); key != "" {
		digest := sha256.Sum256([]byte(key))
		return fmt.Sprintf("heartbeat-%x.json", digest[:12])
	}
	return fmt.Sprintf("%s-%s.json", time.Now().UTC().Format("20060102T150405.000000000Z"), env.ID)
}

// WriteInbox commits one envelope to an inbox atomically and returns its path.
// The directory and file are owner-only.
func WriteInbox(inbox string, env Envelope, prompt string) (string, error) {
	if strings.TrimSpace(inbox) == "" {
		return "", errors.New("inbox path is required")
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("prompt is empty")
	}
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		return "", fmt.Errorf("create inbox: %w", err)
	}
	name := inboxFileName(env)
	tmp, err := os.CreateTemp(inbox, "."+name+"-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create inbox temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("set inbox permissions: %w", err)
	}
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(inboxFile{Version: InboxVersion, Envelope: env, Prompt: prompt}); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("encode envelope: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close envelope: %w", err)
	}
	final := filepath.Join(inbox, name)
	if err := os.Rename(tmpPath, final); err != nil {
		return "", fmt.Errorf("commit envelope: %w", err)
	}
	return final, nil
}

// ReadInboxFile reads one envelope file's prompt. Files without a version are
// version 1.
func ReadInboxFile(path string) (Envelope, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return Envelope{}, "", fmt.Errorf("open envelope: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(bufio.NewReader(io.LimitReader(f, MaxInboxFileBytes+1)))
	if err != nil {
		return Envelope{}, "", fmt.Errorf("read envelope: %w", err)
	}
	if len(data) > MaxInboxFileBytes {
		return Envelope{}, "", fmt.Errorf("envelope exceeds %d bytes", MaxInboxFileBytes)
	}
	var file inboxFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Envelope{}, "", fmt.Errorf("decode envelope: %w", err)
	}
	if file.Version > InboxVersion {
		return Envelope{}, "", fmt.Errorf("envelope version %d is newer than %d", file.Version, InboxVersion)
	}
	if strings.TrimSpace(file.Prompt) == "" {
		return Envelope{}, "", errors.New("envelope prompt is empty")
	}
	return file.Envelope, file.Prompt, nil
}

const (
	relayDoneDir           = "done"
	relayFailedDir         = "failed"
	relayDedupeFile        = ".dedupe.json"
	relayBatchCommitPrefix = ".batch-commit-"
	dedupeIndexVersion     = 1
	maxDedupeEntries       = 4096
	defaultBatchWindow     = 250 * time.Millisecond
	defaultMaxBatchSize    = 8
)

// BatchOptions controls how one relay groups pending chat messages. The zero
// value enables the small default batch window. Set Disabled to deliver every
// envelope separately.
type BatchOptions struct {
	BatchWindow  time.Duration
	MaxBatchSize int
	Disabled     bool
}

func (o BatchOptions) normalized() BatchOptions {
	if o.Disabled {
		return BatchOptions{Disabled: true}
	}
	if o.BatchWindow <= 0 {
		o.BatchWindow = defaultBatchWindow
	}
	if o.MaxBatchSize <= 0 {
		o.MaxBatchSize = defaultMaxBatchSize
	}
	return o
}

type dedupeState struct {
	Version int      `json:"version"`
	Keys    []string `json:"keys"`
	Evicted bool     `json:"evicted,omitempty"`
}

// dedupeIndex is a bounded, persistent hot index. The first open without an
// index preheats it from done/. Once entries have been evicted, done/ remains
// the durable fallback for an index miss; before then misses are O(1).
type dedupeIndex struct {
	inbox   string
	keys    map[string]struct{}
	order   []string
	evicted bool
	readDir func(string) ([]os.DirEntry, error)
}

func loadDedupeIndex(inbox string) (*dedupeIndex, error) {
	index := &dedupeIndex{inbox: inbox, keys: map[string]struct{}{}, readDir: os.ReadDir}
	path := filepath.Join(inbox, relayDedupeFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := index.preheatFromDone(); err != nil {
			return nil, err
		}
		if err := index.persist(); err != nil {
			return nil, err
		}
		return index, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read relay dedupe index: %w", err)
	}
	var state dedupeState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("decode relay dedupe index: %w", err)
	}
	if state.Version > dedupeIndexVersion {
		return nil, fmt.Errorf("relay dedupe index version %d is newer than %d", state.Version, dedupeIndexVersion)
	}
	for _, key := range state.Keys {
		index.add(strings.TrimSpace(key))
	}
	index.evicted = state.Evicted || index.evicted
	return index, nil
}

func (d *dedupeIndex) add(key string) bool {
	if key == "" {
		return false
	}
	if _, exists := d.keys[key]; exists {
		return false
	}
	d.keys[key] = struct{}{}
	d.order = append(d.order, key)
	for len(d.order) > maxDedupeEntries {
		delete(d.keys, d.order[0])
		d.order = d.order[1:]
		d.evicted = true
	}
	return true
}

func (d *dedupeIndex) has(env Envelope) bool {
	for _, key := range envelopeDedupeKeys(env) {
		if _, ok := d.keys[key]; ok {
			return true
		}
	}
	return false
}

func (d *dedupeIndex) remember(envelopes ...Envelope) error {
	changed := false
	for _, env := range envelopes {
		for _, key := range envelopeDedupeKeys(env) {
			changed = d.add(key) || changed
		}
	}
	if !changed {
		return nil
	}
	return d.persist()
}

func (d *dedupeIndex) persist() error {
	return writeRelayJSON(d.inbox, relayDedupeFile, dedupeState{
		Version: dedupeIndexVersion,
		Keys:    d.order,
		Evicted: d.evicted,
	})
}

func envelopeDedupeKeys(env Envelope) []string {
	keys := make([]string, 0, 2)
	if id := strings.TrimSpace(env.ID); id != "" {
		keys = append(keys, "envelope:"+id)
	}
	if id, chatID := strings.TrimSpace(env.MessageID), strings.TrimSpace(env.ChatID); id != "" && chatID != "" {
		keys = append(keys, "message:"+strings.TrimSpace(env.Channel)+":"+chatID+":"+id)
	}
	return keys
}

func (d *dedupeIndex) delivered(env Envelope) (bool, error) {
	if d.has(env) {
		return true, nil
	}
	if !d.evicted {
		return false, nil
	}
	return d.scanDone(env)
}

func (d *dedupeIndex) preheatFromDone() error {
	entries, err := d.readDir(filepath.Join(d.inbox, relayDoneDir))
	if err != nil {
		return fmt.Errorf("read delivered envelopes: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		archived, _, err := ReadInboxFile(filepath.Join(d.inbox, relayDoneDir, entry.Name()))
		if err != nil {
			continue
		}
		for _, key := range envelopeDedupeKeys(archived) {
			d.add(key)
		}
	}
	return nil
}

func (d *dedupeIndex) scanDone(env Envelope) (bool, error) {
	want := map[string]struct{}{}
	for _, key := range envelopeDedupeKeys(env) {
		want[key] = struct{}{}
	}
	if len(want) == 0 {
		return false, nil
	}
	entries, err := d.readDir(filepath.Join(d.inbox, relayDoneDir))
	if err != nil {
		return false, fmt.Errorf("read delivered envelopes: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		archived, _, err := ReadInboxFile(filepath.Join(d.inbox, relayDoneDir, entry.Name()))
		if err != nil {
			continue
		}
		for _, key := range envelopeDedupeKeys(archived) {
			if _, ok := want[key]; ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func writeRelayJSON(dir, name string, value any) error {
	tmp, err := os.CreateTemp(dir, "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, filepath.Join(dir, name))
}

// relayLock records the relay that consumes an inbox: `<inbox>/.relay.lock/
// owner.json`. A lock whose process (or, when set, messaging socket) is gone
// is stale.
type relayLock struct {
	PID        int    `json:"pid"`
	SocketPath string `json:"socket_path,omitempty"`
}

func lockDir(inbox string) string { return filepath.Join(inbox, ".relay.lock") }

func readRelayLock(inbox string) (relayLock, error) {
	data, err := os.ReadFile(filepath.Join(lockDir(inbox), "owner.json"))
	if err != nil {
		return relayLock{}, err
	}
	var owner relayLock
	if err := json.Unmarshal(data, &owner); err != nil {
		return relayLock{}, err
	}
	if owner.PID <= 0 {
		return relayLock{}, errors.New("invalid relay lock")
	}
	return owner, nil
}

func (owner relayLock) live() bool {
	if !processIsAlive(owner.PID) {
		return false
	}
	if strings.TrimSpace(owner.SocketPath) == "" {
		return true
	}
	return socketIsLive(owner.SocketPath)
}

func prepareRelayInbox(inbox string) error {
	for _, dir := range []string{inbox, filepath.Join(inbox, relayDoneDir), filepath.Join(inbox, relayFailedDir)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("secure %s: %w", dir, err)
		}
	}
	return nil
}

// drainInbox delivers queued envelopes with default batching. It remains a
// small compatibility wrapper for consumers that do not expose options.
func drainInbox(inbox string, deliver func(prompt string) error, logf func(string, ...any)) (int, error) {
	return drainInboxWithOptions(inbox, BatchOptions{}, deliver, logf)
}

type queuedEnvelope struct {
	path    string
	name    string
	env     Envelope
	prompt  string
	aliases []*queuedEnvelope
}

type committedEnvelope struct {
	QueueName string   `json:"queue_name"`
	DoneName  string   `json:"done_name"`
	Envelope  Envelope `json:"envelope"`
}

type batchCommit struct {
	Version int                 `json:"version"`
	Files   []committedEnvelope `json:"files"`
}

// drainInboxWithOptions moves pending envelopes into one agent session. It
// first recovers a batch that was accepted by the session but interrupted
// while moving files into done/. A delivery failure leaves every member of its
// batch queued.
func drainInboxWithOptions(inbox string, options BatchOptions, deliver func(prompt string) error, logf func(string, ...any)) (int, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	deduper, err := loadDedupeIndex(inbox)
	if err != nil {
		return 0, err
	}
	n, err := recoverCommittedBatches(inbox, deduper, logf)
	if err != nil {
		return n, err
	}

	entries, err := os.ReadDir(inbox)
	if err != nil {
		return n, fmt.Errorf("read inbox: %w", err)
	}
	items := make([]*queuedEnvelope, 0, len(entries))
	pending := map[string]*queuedEnvelope{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(inbox, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return n, err
		}
		if !info.Mode().IsRegular() {
			logf("relay ignored non-regular inbox entry %s", entry.Name())
			continue
		}
		env, prompt, err := ReadInboxFile(path)
		if err != nil {
			if moveErr := moveToDirectory(path, filepath.Join(inbox, relayFailedDir), entry.Name()); moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
				return n, fmt.Errorf("quarantine invalid envelope: %w", moveErr)
			}
			logf("relay quarantined invalid envelope %s: %v", entry.Name(), err)
			continue
		}
		item := &queuedEnvelope{path: path, name: entry.Name(), env: env, prompt: prompt}
		alreadyDelivered, err := deduper.delivered(env)
		if err != nil {
			return n, err
		}
		if alreadyDelivered {
			if err := archiveKnownDuplicate(inbox, item, deduper); err != nil {
				return n, err
			}
			n++
			logf("relay skipped duplicate %s", entry.Name())
			continue
		}

		var primary *queuedEnvelope
		for _, key := range envelopeDedupeKeys(env) {
			if candidate := pending[key]; candidate != nil {
				primary = candidate
				break
			}
		}
		if primary != nil {
			primary.aliases = append(primary.aliases, item)
			for _, key := range envelopeDedupeKeys(env) {
				pending[key] = primary
			}
			continue
		}
		items = append(items, item)
		for _, key := range envelopeDedupeKeys(env) {
			pending[key] = item
		}
	}

	options = options.normalized()
	for len(items) > 0 {
		batch, rest := nextBatch(items, options)
		if err := deliver(batchPrompt(batch)); err != nil {
			return n, err
		}
		if err := archiveDeliveredBatch(inbox, batch, deduper); err != nil {
			return n, err
		}
		for _, item := range batch {
			n += 1 + len(item.aliases)
			logf("relay delivered %s", item.name)
		}
		items = rest
	}
	return n, nil
}

func nextBatch(items []*queuedEnvelope, options BatchOptions) ([]*queuedEnvelope, []*queuedEnvelope) {
	first := items[0]
	if options.Disabled {
		return []*queuedEnvelope{first}, items[1:]
	}
	key := inboxBatchKey(first.env)
	start, ok := envelopeTime(first.env)
	if key == "" || !ok {
		return []*queuedEnvelope{first}, items[1:]
	}
	batch := []*queuedEnvelope{first}
	rest := make([]*queuedEnvelope, 0, len(items)-1)
	for _, item := range items[1:] {
		at, hasTime := envelopeTime(item.env)
		if len(batch) < options.MaxBatchSize && hasTime && inboxBatchKey(item.env) == key && !at.Before(start) && at.Sub(start) <= options.BatchWindow {
			batch = append(batch, item)
			continue
		}
		rest = append(rest, item)
	}
	sort.SliceStable(batch, func(i, j int) bool {
		left, _ := envelopeTime(batch[i].env)
		right, _ := envelopeTime(batch[j].env)
		if left.Equal(right) {
			return batch[i].name < batch[j].name
		}
		return left.Before(right)
	})
	return batch, rest
}

func inboxBatchKey(env Envelope) string {
	channel := strings.TrimSpace(env.Channel)
	chatID := strings.TrimSpace(env.ChatID)
	if channel == "" || chatID == "" || channel == "schedule" {
		return ""
	}
	return strings.Join([]string{strings.TrimSpace(env.SelectedAgent), channel, chatID, envelopeThreadKey(env)}, "\x00")
}

func envelopeThreadKey(env Envelope) string {
	if threadTS := strings.TrimSpace(env.ThreadTS); threadTS != "" {
		return threadTS
	}
	return strings.TrimSpace(env.ThreadID)
}

func envelopeTime(env Envelope) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(env.ReceivedAt))
	return parsed, err == nil
}

func batchPrompt(batch []*queuedEnvelope) string {
	if len(batch) == 1 {
		return batch[0].prompt
	}
	var b strings.Builder
	b.WriteString("# FractalBot Inbound Message Batch\n\n")
	b.WriteString("The following pending messages are from the same conversation and are ordered by timestamp. Treat them as one delivery while preserving each message's routing context.\n")
	for i, item := range batch {
		fmt.Fprintf(&b, "\n## Message %d\n- envelope_id: %s\n- message_id: %s\n- user_id: %s\n- timestamp: %s\n\n", i+1, orUnknownValue(item.env.ID), orUnknownValue(item.env.MessageID), orUnknownValue(item.env.UserID), orUnknownValue(item.env.ReceivedAt))
		b.WriteString(item.prompt)
		if !strings.HasSuffix(item.prompt, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func orUnknownValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unknown)"
	}
	return value
}

func archiveKnownDuplicate(inbox string, item *queuedEnvelope, deduper *dedupeIndex) error {
	if err := moveToDirectory(item.path, filepath.Join(inbox, relayDoneDir), item.name); err != nil {
		return fmt.Errorf("archive duplicate envelope: %w", err)
	}
	if err := deduper.remember(item.env); err != nil {
		return fmt.Errorf("record duplicate envelope: %w", err)
	}
	return nil
}

func archiveDeliveredBatch(inbox string, batch []*queuedEnvelope, deduper *dedupeIndex) error {
	files := flattenBatch(batch)
	commit := batchCommit{Version: 1, Files: make([]committedEnvelope, 0, len(files))}
	usedNames := map[string]bool{}
	for _, item := range files {
		doneName, err := availableDoneName(inbox, item.name, usedNames)
		if err != nil {
			return err
		}
		usedNames[doneName] = true
		commit.Files = append(commit.Files, committedEnvelope{QueueName: item.name, DoneName: doneName, Envelope: item.env})
	}
	commitName := fmt.Sprintf("%s%s.json", relayBatchCommitPrefix, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := writeRelayJSON(filepath.Join(inbox, relayDoneDir), commitName, commit); err != nil {
		return fmt.Errorf("write batch archive commit: %w", err)
	}
	for _, file := range commit.Files {
		if err := os.Rename(filepath.Join(inbox, file.QueueName), filepath.Join(inbox, relayDoneDir, file.DoneName)); err != nil {
			return fmt.Errorf("archive delivered batch: %w", err)
		}
	}
	if err := rememberCommittedBatch(deduper, commit); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(inbox, relayDoneDir, commitName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove batch archive commit: %w", err)
	}
	return nil
}

func flattenBatch(batch []*queuedEnvelope) []*queuedEnvelope {
	files := make([]*queuedEnvelope, 0, len(batch))
	for _, item := range batch {
		files = append(files, item)
		files = append(files, item.aliases...)
	}
	return files
}

func recoverCommittedBatches(inbox string, deduper *dedupeIndex, logf func(string, ...any)) (int, error) {
	done := filepath.Join(inbox, relayDoneDir)
	entries, err := os.ReadDir(done)
	if err != nil {
		return 0, fmt.Errorf("read batch archive commits: %w", err)
	}
	n := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), relayBatchCommitPrefix) || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(done, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return n, fmt.Errorf("read batch archive commit: %w", err)
		}
		var commit batchCommit
		if err := json.Unmarshal(data, &commit); err != nil || commit.Version != 1 || len(commit.Files) == 0 {
			if err == nil {
				err = errors.New("invalid batch archive commit")
			}
			return n, fmt.Errorf("decode batch archive commit: %w", err)
		}
		for _, file := range commit.Files {
			destination := filepath.Join(done, file.DoneName)
			if _, err := os.Lstat(destination); err == nil {
				continue
			} else if !errors.Is(err, os.ErrNotExist) {
				return n, err
			}
			if err := os.Rename(filepath.Join(inbox, file.QueueName), destination); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					logf("relay recovered batch receipt %s with missing queue file %s", entry.Name(), file.QueueName)
					continue
				}
				return n, fmt.Errorf("recover delivered batch: %w", err)
			}
			n++
		}
		if err := rememberCommittedBatch(deduper, commit); err != nil {
			return n, err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return n, fmt.Errorf("remove recovered batch archive commit: %w", err)
		}
	}
	return n, nil
}

func rememberCommittedBatch(deduper *dedupeIndex, commit batchCommit) error {
	envelopes := make([]Envelope, 0, len(commit.Files))
	for _, file := range commit.Files {
		envelopes = append(envelopes, file.Envelope)
	}
	if err := deduper.remember(envelopes...); err != nil {
		return fmt.Errorf("record delivered batch: %w", err)
	}
	return nil
}

func moveToDirectory(source, directory, preferredName string) error {
	name, err := availableName(directory, preferredName, nil)
	if err != nil {
		return err
	}
	return os.Rename(source, filepath.Join(directory, name))
}

func availableDoneName(inbox, preferredName string, used map[string]bool) (string, error) {
	return availableName(filepath.Join(inbox, relayDoneDir), preferredName, used)
}

func availableName(directory, preferredName string, used map[string]bool) (string, error) {
	ext := filepath.Ext(preferredName)
	base := strings.TrimSuffix(preferredName, ext)
	for suffix := 0; ; suffix++ {
		name := preferredName
		if suffix > 0 {
			name = fmt.Sprintf("%s.%d%s", base, suffix, ext)
		}
		if used != nil && used[name] {
			continue
		}
		_, err := os.Lstat(filepath.Join(directory, name))
		if errors.Is(err, os.ErrNotExist) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// RelayRunning reports whether a live relay consumes an inbox.
func RelayRunning(inbox string) bool {
	if strings.TrimSpace(inbox) == "" {
		return false
	}
	owner, err := readRelayLock(inbox)
	return err == nil && owner.live()
}

// ErrRelayRunning reports that another live relay holds the inbox.
var ErrRelayRunning = errors.New("a relay already consumes this inbox")

// acquireRelayLock takes the inbox for this process, replacing a stale lock.
func acquireRelayLock(inbox, socketPath string) (func(), error) {
	dir := lockDir(inbox)
	for attempt := 0; attempt < 2; attempt++ {
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			data, _ := json.Marshal(relayLock{PID: os.Getpid(), SocketPath: socketPath})
			if err := os.WriteFile(filepath.Join(dir, "owner.json"), data, 0o600); err != nil {
				_ = os.RemoveAll(dir)
				return nil, fmt.Errorf("write relay lock: %w", err)
			}
			return func() {
				if owner, err := readRelayLock(inbox); err == nil && owner.PID == os.Getpid() {
					_ = os.RemoveAll(dir)
				}
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create relay lock: %w", err)
		}
		if owner, err := readRelayLock(inbox); err == nil && owner.live() {
			return nil, fmt.Errorf("%w (pid %d)", ErrRelayRunning, owner.PID)
		}
		if err := os.RemoveAll(dir); err != nil {
			return nil, fmt.Errorf("remove stale relay lock: %w", err)
		}
	}
	return nil, errors.New("acquire relay lock")
}

func socketIsLive(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode()&os.ModeSocket != 0
}
