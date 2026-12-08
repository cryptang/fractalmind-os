package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/followup"
)

type followupScheduleRequest struct {
	Delay     string `json:"delay,omitempty"`
	At        string `json:"at,omitempty"`
	Agent     string `json:"agent"`
	Prompt    string `json:"prompt"`
	DedupeKey string `json:"dedupe_key,omitempty"`
}

type followupCancelRequest struct {
	ID        string `json:"id,omitempty"`
	Agent     string `json:"agent,omitempty"`
	DedupeKey string `json:"dedupe_key,omitempty"`
}

type followupResponse struct {
	Status  string           `json:"status"`
	Timer   *followup.Timer  `json:"timer,omitempty"`
	Timers  []followup.Timer `json:"timers,omitempty"`
	Deduped bool             `json:"deduped,omitempty"`
	Error   string           `json:"error,omitempty"`
}

func (s *Server) handleFollowups(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRequest(r) {
		writeJSON(w, http.StatusForbidden, followupResponse{Status: "error", Error: "follow-up API is restricted to loopback clients"})
		return
	}
	if s.followups == nil {
		writeJSON(w, http.StatusServiceUnavailable, followupResponse{Status: "error", Error: "follow-up scheduler is not running"})
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.scheduleFollowup(w, r)
	case http.MethodGet:
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		writeJSON(w, http.StatusOK, followupResponse{Status: "ok", Timers: s.followups.List(agent)})
	case http.MethodDelete:
		s.cancelFollowup(w, r)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, followupResponse{Status: "error", Error: "method not allowed"})
	}
}

func (s *Server) scheduleFollowup(w http.ResponseWriter, r *http.Request) {
	var request followupScheduleRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, followupResponse{Status: "error", Error: "invalid JSON payload"})
		return
	}
	agent := strings.TrimSpace(request.Agent)
	if _, ok := s.config.Agents[agent]; !ok {
		writeJSON(w, http.StatusBadRequest, followupResponse{Status: "error", Error: "agent is not configured"})
		return
	}
	now := time.Now()
	due, err := followup.ParseWhen(request.Delay, request.At, now)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, followupResponse{Status: "error", Error: err.Error()})
		return
	}
	timer, deduped, err := s.followups.Schedule(agent, request.Prompt, request.DedupeKey, due, now)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, followupResponse{Status: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, followupResponse{Status: "ok", Timer: &timer, Deduped: deduped})
}

func (s *Server) cancelFollowup(w http.ResponseWriter, r *http.Request) {
	var request followupCancelRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, followupResponse{Status: "error", Error: "invalid JSON payload"})
		return
	}
	timer, err := s.followups.Cancel(request.ID, request.Agent, request.DedupeKey)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, followup.ErrNotFound) {
			status = http.StatusNotFound
		}
		if errors.Is(err, followup.ErrNotPending) {
			status = http.StatusConflict
		}
		writeJSON(w, status, followupResponse{Status: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, followupResponse{Status: "ok", Timer: &timer})
}
