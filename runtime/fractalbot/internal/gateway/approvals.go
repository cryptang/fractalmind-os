package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/approvals"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/channels"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/router"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

const defaultApprovalLifetime = 15 * time.Minute

type approvalCardTransport interface {
	SendApprovalCard(context.Context, string, string, string, channels.ApprovalCard) (string, error)
	UpdateApprovalCard(context.Context, string, string, string, string, channels.ApprovalCard) error
}

type managerApprovalTransport struct{ manager *channels.Manager }

func (t managerApprovalTransport) SendApprovalCard(ctx context.Context, channel, receiverID, chatID string, card channels.ApprovalCard) (string, error) {
	return t.manager.SendApprovalCard(ctx, channel, receiverID, chatID, card)
}

func (t managerApprovalTransport) UpdateApprovalCard(ctx context.Context, channel, receiverID, chatID, messageID string, card channels.ApprovalCard) error {
	return t.manager.UpdateApprovalCard(ctx, channel, receiverID, chatID, messageID, card)
}

// approvalService owns only request state and durable callback routing. It has
// no execution hook: agents remain responsible for deciding what, if anything,
// to do after receiving the resulting inbox event.
type approvalService struct {
	cfg       *configv2.Config
	store     *approvals.Store
	transport approvalCardTransport
	router    *router.Router
	now       func() time.Time
}

func newApprovalService(cfg *configv2.Config, transport approvalCardTransport, rt *router.Router) *approvalService {
	if rt == nil {
		rt = router.New(cfg, nil)
	}
	return &approvalService{
		cfg:       cfg,
		store:     approvals.NewStore(cfg.Paths().Approvals()),
		transport: transport,
		router:    rt,
		now:       time.Now,
	}
}

type approvalRequest struct {
	Agent           string `json:"agent"`
	Channel         string `json:"channel"`
	ChatID          string `json:"chat_id"`
	ReceiverID      string `json:"receiver_id,omitempty"`
	Summary         string `json:"summary"`
	ExpiresInSecond int64  `json:"expires_in_seconds,omitempty"`
}

type approvalDecisionRequest struct {
	Decision string `json:"decision"`
	Actor    string `json:"actor"`
}

func (s *approvalService) Request(ctx context.Context, req approvalRequest) (approvals.Approval, error) {
	if s == nil || s.cfg == nil || s.store == nil || s.transport == nil {
		return approvals.Approval{}, errors.New("approval service unavailable")
	}
	req.Agent = strings.TrimSpace(req.Agent)
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	req.ChatID = strings.TrimSpace(req.ChatID)
	req.ReceiverID = strings.TrimSpace(req.ReceiverID)
	req.Summary = strings.TrimSpace(req.Summary)
	if _, ok := s.cfg.Agents[req.Agent]; !ok {
		return approvals.Approval{}, fmt.Errorf("agent %q is not configured", req.Agent)
	}
	if approvalChannelType(req.Channel) != "feishu" && req.Channel != "telegram" {
		return approvals.Approval{}, errors.New("channel must be feishu or telegram")
	}
	lifetime := defaultApprovalLifetime
	if req.ExpiresInSecond != 0 {
		if req.ExpiresInSecond < 1 || req.ExpiresInSecond > int64((24*time.Hour).Seconds()) {
			return approvals.Approval{}, errors.New("expires_in_seconds must be between 1 and 86400")
		}
		lifetime = time.Duration(req.ExpiresInSecond) * time.Second
	}
	a, err := s.store.Create(req.Agent, req.Channel, req.ChatID, req.ReceiverID, req.Summary, s.now().UTC().Add(lifetime))
	if err != nil {
		return approvals.Approval{}, err
	}
	messageID, err := s.transport.SendApprovalCard(ctx, a.Channel, a.ReceiverID, a.ChatID, approvalCard(a))
	if err != nil {
		return a, fmt.Errorf("send approval card: %w", err)
	}
	return s.store.SetMessageID(a.ApprovalID, messageID)
}

// HandleCallback applies a platform decision exactly once. Repeated presses
// and expired requests are intentionally successful no-ops to prevent a chat
// platform retry from producing duplicate agent wakeups.
func (s *approvalService) HandleCallback(ctx context.Context, callback channels.ApprovalCallback) error {
	if s == nil || s.store == nil {
		return errors.New("approval service unavailable")
	}
	before, err := s.store.Get(callback.ApprovalID)
	if err != nil {
		return err
	}
	// Platform callbacks must bind their decision to the card that was sent.
	// The loopback HTTP/CLI decision API intentionally has no platform fields:
	// it is an authenticated local control path, not a platform callback.
	if strings.TrimSpace(callback.Channel) != "" {
		channel := strings.ToLower(strings.TrimSpace(callback.Channel))
		if approvalChannelType(before.Channel) != channel {
			return errors.New("approval channel mismatch")
		}
		if before.Channel == "feishu" || strings.HasPrefix(before.Channel, "feishu.") || strings.HasPrefix(before.Channel, "feishu/") {
			if before.ReceiverID != "" && callback.ReceiverID != "" && before.ReceiverID != strings.TrimSpace(callback.ReceiverID) {
				return errors.New("approval receiver_id mismatch")
			}
			// A card sent to a Feishu open_id is reported back with the direct-chat
			// open_chat_id, not the recipient's open_id. Its immutable message ID is
			// therefore the binding. Group cards require both identifiers.
			if strings.HasPrefix(before.ChatID, "ou_") {
				if before.MessageID == "" || before.MessageID != strings.TrimSpace(callback.MessageID) {
					return errors.New("approval message_id mismatch")
				}
			} else if strings.TrimSpace(callback.ChatID) != "" && before.ChatID != strings.TrimSpace(callback.ChatID) {
				return errors.New("approval chat_id mismatch")
			} else if before.MessageID == "" || before.MessageID != strings.TrimSpace(callback.MessageID) {
				return errors.New("approval message_id mismatch")
			}
		} else if strings.TrimSpace(callback.ChatID) != "" && before.ChatID != strings.TrimSpace(callback.ChatID) {
			return errors.New("approval chat_id mismatch")
		}
	}
	a, changed, err := s.store.DecideAt(callback.ApprovalID, callback.Decision, callback.Actor, s.now().UTC())
	if err != nil {
		return err
	}
	if !changed {
		// A second press is a deliberate no-op. An expiry gets reflected in its
		// card but never creates a completion event.
		if a.Status == approvals.StatusExpired {
			_ = s.updateCard(ctx, a)
		}
		if (a.Status == approvals.StatusApproved || a.Status == approvals.StatusRejected) && !a.EventWritten {
			return s.ensureResultEvent(ctx, a)
		}
		return nil
	}
	// Card updates are cosmetic but happen before routing. Do not lose an
	// already approved/rejected human decision if the remote card-update API
	// is transiently unavailable; its durable inbox event is more important.
	_ = s.updateCard(ctx, a)
	return s.ensureResultEvent(ctx, a)
}

func (s *approvalService) updateCard(ctx context.Context, a approvals.Approval) error {
	if strings.TrimSpace(a.MessageID) == "" {
		return nil
	}
	return s.transport.UpdateApprovalCard(ctx, a.Channel, a.ReceiverID, a.ChatID, a.MessageID, approvalCard(a))
}

func approvalCard(a approvals.Approval) channels.ApprovalCard {
	expires, _ := time.Parse(time.RFC3339Nano, a.ExpiresAt)
	return channels.ApprovalCard{ApprovalID: a.ApprovalID, Summary: a.Summary, Status: a.Status, Actor: a.Actor, ExpiresAt: expires}
}

type approvalResultEvent struct {
	Type       string `json:"type"`
	ApprovalID string `json:"approval_id"`
	Decision   string `json:"decision"`
	Actor      string `json:"actor"`
	Timestamp  string `json:"timestamp"`
}

func (s *approvalService) ensureResultEvent(ctx context.Context, a approvals.Approval) error {
	if a.Status != approvals.StatusApproved && a.Status != approvals.StatusRejected {
		return nil
	}
	if a.EventWritten {
		return nil
	}
	now := s.now().UTC().Format(time.RFC3339Nano)
	event := approvalResultEvent{Type: "approval_result", ApprovalID: a.ApprovalID, Decision: a.Status, Actor: a.Actor, Timestamp: now}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal approval event: %w", err)
	}
	env := localruntime.Envelope{
		ID:            "approval-" + a.ApprovalID,
		ReceivedAt:    now,
		Source:        "approval",
		CoalesceKey:   "approval-result:" + a.ApprovalID,
		Channel:       a.Channel,
		ChatID:        a.ChatID,
		UserID:        a.Actor,
		SelectedAgent: a.Agent,
		Text:          string(data),
	}
	prompt := "# FractalBot approval result\n\n" + string(data) + "\n\nThe gateway only recorded this human decision. Decide any follow-up action in the agent."
	res := s.router.DeliverDurable(ctx, a.Agent, "approval", localruntime.Request{Envelope: env, Prompt: prompt})
	if res.Status == localruntime.Failed {
		return fmt.Errorf("route approval result event: %w", res.Err)
	}
	_, err = s.store.MarkEventWritten(a.ApprovalID)
	return err
}

func approvalChannelType(channel string) string {
	channel = strings.ToLower(strings.TrimSpace(channel))
	if i := strings.IndexAny(channel, "./"); i >= 0 {
		return channel[:i]
	}
	return channel
}

// approvalEventName is retained as a small invariant check in tests: the
// coalesced inbox filename must remain stable across a gateway restart.
func approvalEventName(id string) string {
	digest := sha256.Sum256([]byte("approval-result:" + id))
	return fmt.Sprintf("heartbeat-%x.json", digest[:12])
}

type approvalResponse struct {
	Status   string              `json:"status"`
	Approval *approvals.Approval `json:"approval,omitempty"`
	Error    string              `json:"error,omitempty"`
}

// handleApprovals exposes a loopback-only API used by the CLI and the local
// stdio MCP server. Channel callbacks use their authenticated native adapters
// and never need to call this endpoint.
func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRequest(r) {
		writeJSON(w, http.StatusForbidden, approvalResponse{Status: "error", Error: "approval API is restricted to loopback clients"})
		return
	}
	if s.approvals == nil {
		writeJSON(w, http.StatusServiceUnavailable, approvalResponse{Status: "error", Error: "approval service unavailable"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/approvals")
	if path == "" || path == "/" {
		s.handleApprovalCreate(w, r)
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 2 || parts[1] != "decision" {
		writeJSON(w, http.StatusNotFound, approvalResponse{Status: "error", Error: "approval endpoint not found"})
		return
	}
	s.handleApprovalDecision(w, r, parts[0])
}

func (s *Server) handleApprovalCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, approvalResponse{Status: "error", Error: "method not allowed"})
		return
	}
	var req approvalRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, approvalResponse{Status: "error", Error: "invalid JSON payload"})
		return
	}
	a, err := s.approvals.Request(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, approvalResponse{Status: "error", Error: s.redact(err.Error())})
		return
	}
	writeJSON(w, http.StatusCreated, approvalResponse{Status: "ok", Approval: &a})
}

func (s *Server) handleApprovalDecision(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, approvalResponse{Status: "error", Error: "method not allowed"})
		return
	}
	var req approvalDecisionRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, approvalResponse{Status: "error", Error: "invalid JSON payload"})
		return
	}
	if err := s.approvals.HandleCallback(r.Context(), channels.ApprovalCallback{ApprovalID: id, Decision: req.Decision, Actor: req.Actor}); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeJSON(w, status, approvalResponse{Status: "error", Error: s.redact(err.Error())})
		return
	}
	a, err := s.approvals.store.Get(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, approvalResponse{Status: "error", Error: s.redact(err.Error())})
		return
	}
	writeJSON(w, http.StatusOK, approvalResponse{Status: "ok", Approval: &a})
}
