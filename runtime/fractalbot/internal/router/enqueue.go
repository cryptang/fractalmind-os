package router

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

// EnqueueDurable delivers one follow-up through the agent's existing runtime.
// Inbox runtimes (claudeDesktop, antigravity, geminiApp) write a normal inbox
// envelope, so an embedded relay or `fractalbot relay` delivers it. The
// coalesce key is the timer id, so a retry after a crash replaces the queued
// file instead of appending a second one. Other runtimes use their Adapter.
func (r *Router) EnqueueDurable(ctx context.Context, agent, id string, due time.Time, prompt string) error {
	if r == nil || r.cfg == nil {
		return errors.New("router is not configured")
	}
	if _, ok := r.cfg.Agents[agent]; !ok {
		return fmt.Errorf("agent %q is not configured", agent)
	}
	received := time.Now().UTC()
	if due.IsZero() {
		due = received
	}
	env := localruntime.Envelope{
		ID:            id,
		ReceivedAt:    received.Format(time.RFC3339Nano),
		Source:        "followup",
		JobID:         id,
		RunID:         id,
		ScheduledAt:   due.UTC().Format(time.RFC3339Nano),
		CoalesceKey:   "followup:" + id,
		Channel:       "followup",
		SelectedAgent: agent,
		Text:          prompt,
	}
	res := r.deliver(ctx, agent, localruntime.Request{Envelope: env, Prompt: prompt})
	if res.Err != nil {
		return res.Err
	}
	if res.Status == localruntime.Failed {
		return errors.New("follow-up delivery failed")
	}
	return nil
}
