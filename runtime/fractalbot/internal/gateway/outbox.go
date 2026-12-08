package gateway

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/channels"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/outbox"
)

func (s *Server) clock() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

// deliverOutbox is the dispatcher's channel call. It uses the same bus path
// as a synchronous send, including receiver routing and in-memory rate limits.
func (s *Server) deliverOutbox(ctx context.Context, entry outbox.Entry) error {
	if s.messageBus == nil {
		return errors.New("message bus unavailable")
	}
	_, err := s.messageBus.PublishOutbound(ctx, entry.Channel, channels.OutboundMessage{
		To:         entry.To,
		Text:       entry.Text,
		ThreadTS:   entry.ThreadTS,
		Images:     append([]string(nil), entry.Images...),
		ReceiverID: entry.ReceiverID,
	})
	if err != nil {
		return errors.New(s.redact(err.Error()))
	}
	return nil
}

func (s *Server) enqueueOutbox(w http.ResponseWriter, request messageSendRequest) {
	if s.outboxStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, messageSendResponse{Status: "error", Error: "outbox unavailable"})
		return
	}
	channel, err := s.channels.ResolveOutboundChannel(request.Channel, request.ReceiverID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, messageSendResponse{Status: "error", Error: err.Error()})
		return
	}
	request.Channel = channel
	now := s.clock()
	var notBefore time.Time
	if !request.Urgent && s.config != nil {
		release, err := outbox.ReleaseAt(now, s.config.QuietHours, s.config.Timezone, request.Channel, request.Agent)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, messageSendResponse{Status: "error", Error: err.Error()})
			return
		}
		notBefore = release
	}
	entry, deduped, err := s.outboxStore.Enqueue(outbox.Message{
		Channel:    request.Channel,
		To:         request.To,
		Text:       request.Text,
		ThreadTS:   request.ThreadTS,
		Images:     request.Images,
		ReceiverID: request.ReceiverID,
		Agent:      request.Agent,
		DedupeKey:  request.DedupeKey,
		Urgent:     request.Urgent,
		NotBefore:  notBefore,
	}, now)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, messageSendResponse{Status: "error", Error: err.Error()})
		return
	}
	resp := messageSendResponse{
		Channel:  request.Channel,
		To:       request.To,
		ThreadTS: request.ThreadTS,
		ID:       entry.ID,
		Deduped:  deduped,
	}
	switch entry.Status {
	case outbox.StatusSent:
		resp.Status = "ok"
		writeJSON(w, http.StatusOK, resp)
	case outbox.StatusDead:
		resp.Status = "dead"
		resp.Error = entry.LastError
		writeJSON(w, http.StatusConflict, resp)
	default:
		resp.Status = "queued"
		writeJSON(w, http.StatusAccepted, resp)
	}
}
