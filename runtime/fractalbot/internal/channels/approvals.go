package channels

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ApprovalCard is the channel-neutral form of a deferred human approval.
// It contains no command payload: the gateway only shows a summary and routes
// the decision back to the requesting agent.
type ApprovalCard struct {
	ApprovalID string
	Summary    string
	Status     string
	Actor      string
	ExpiresAt  time.Time
}

// ApprovalCallback is a normalized platform button press.
type ApprovalCallback struct {
	Channel    string
	ApprovalID string
	Decision   string
	Actor      string
	ChatID     string
	MessageID  string
	ReceiverID string
}

// ApprovalCardSender is implemented by channels that can show/update a card.
type ApprovalCardSender interface {
	SendApprovalCard(context.Context, string, ApprovalCard) (string, error)
	UpdateApprovalCard(context.Context, string, string, ApprovalCard) error
}

// ApprovalCallbackAware receives normalized platform button presses.
type ApprovalCallbackAware interface {
	SetApprovalCallbackHandler(func(context.Context, ApprovalCallback) error)
}

// BuildFeishuApprovalCard returns an interactive-card payload accepted by the
// Feishu IM API. Its action values are deliberately small, signed only by the
// opaque approval ID stored locally, and never contain a command to execute.
func BuildFeishuApprovalCard(card ApprovalCard) map[string]any {
	status := approvalStatusText(card.Status, card.Actor)
	elements := []any{
		map[string]any{"tag": "markdown", "content": "**Approval required**\n" + card.Summary},
		map[string]any{"tag": "note", "elements": []any{map[string]any{"tag": "plain_text", "content": "Expires " + card.ExpiresAt.UTC().Format(time.RFC3339)}}},
	}
	if card.Status == "" || card.Status == "pending" {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []any{
				map[string]any{"tag": "button", "text": map[string]any{"tag": "plain_text", "content": "Approve"}, "type": "primary", "value": map[string]any{"approval_id": card.ApprovalID, "decision": "approved"}},
				map[string]any{"tag": "button", "text": map[string]any{"tag": "plain_text", "content": "Reject"}, "type": "danger", "value": map[string]any{"approval_id": card.ApprovalID, "decision": "rejected"}},
			},
		})
	} else {
		elements = append(elements, map[string]any{"tag": "note", "elements": []any{map[string]any{"tag": "plain_text", "content": status}}})
	}
	return map[string]any{
		"config":   map[string]any{"wide_screen_mode": true, "update_multi": true},
		"header":   map[string]any{"title": map[string]any{"tag": "plain_text", "content": "FractalBot approval"}},
		"elements": elements,
	}
}

// ParseFeishuApprovalCallback normalizes the action value received by the
// Feishu card-action event.
func ParseFeishuApprovalCallback(value map[string]any, actor, chatID, messageID string) (ApprovalCallback, error) {
	id, _ := value["approval_id"].(string)
	decision, _ := value["decision"].(string)
	return normalizeApprovalCallback(id, decision, actor, chatID, messageID)
}

// BuildTelegramApprovalKeyboard creates the Inline Keyboard reply_markup.
func BuildTelegramApprovalKeyboard(card ApprovalCard) map[string]any {
	if card.Status != "" && card.Status != "pending" {
		return map[string]any{"inline_keyboard": [][]any{}}
	}
	return map[string]any{"inline_keyboard": [][]any{{
		map[string]any{"text": "Approve", "callback_data": telegramApprovalData(card.ApprovalID, "approved")},
		map[string]any{"text": "Reject", "callback_data": telegramApprovalData(card.ApprovalID, "rejected")},
	}}}
}

// BuildTelegramApprovalText is kept separate from the keyboard so the exact
// content can also be used when Telegram's message is edited after a choice.
func BuildTelegramApprovalText(card ApprovalCard) string {
	if card.Status != "" && card.Status != "pending" {
		return "FractalBot approval: " + approvalStatusText(card.Status, card.Actor) + "\n" + card.Summary
	}
	return "FractalBot approval required\n" + card.Summary + "\nExpires " + card.ExpiresAt.UTC().Format(time.RFC3339)
}

// ParseTelegramApprovalCallback parses a compact callback_data value.
func ParseTelegramApprovalCallback(data, actor, chatID, messageID string) (ApprovalCallback, error) {
	parts := strings.Split(strings.TrimSpace(data), ":")
	if len(parts) == 4 && parts[0] == "fb" && parts[1] == "apr" {
		decision := map[string]string{"a": "approved", "r": "rejected"}[parts[3]]
		return normalizeApprovalCallback(parts[2], decision, actor, chatID, messageID)
	}
	// Keep accepting pre-release card data so a gateway upgrade does not strand
	// an already-visible approval card. New cards always use the compact form.
	if len(parts) == 4 && parts[0] == "fractalbot" && parts[1] == "approval" {
		return normalizeApprovalCallback(parts[2], parts[3], actor, chatID, messageID)
	}
	return ApprovalCallback{}, errors.New("not a FractalBot approval callback")
}

func telegramApprovalData(id, decision string) string {
	short := map[string]string{"approved": "a", "rejected": "r"}[strings.ToLower(strings.TrimSpace(decision))]
	return "fb:apr:" + strings.TrimSpace(id) + ":" + short
}

func normalizeApprovalCallback(id, decision, actor, chatID, messageID string) (ApprovalCallback, error) {
	id = strings.TrimSpace(id)
	decision = strings.ToLower(strings.TrimSpace(decision))
	if id == "" {
		return ApprovalCallback{}, errors.New("approval_id is required")
	}
	if decision != "approved" && decision != "rejected" {
		return ApprovalCallback{}, fmt.Errorf("invalid approval decision %q", decision)
	}
	return ApprovalCallback{ApprovalID: id, Decision: decision, Actor: strings.TrimSpace(actor), ChatID: strings.TrimSpace(chatID), MessageID: strings.TrimSpace(messageID)}, nil
}

func approvalStatusText(status, actor string) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" || status == "pending" {
		return "Pending"
	}
	label := strings.ToUpper(status[:1]) + status[1:]
	if strings.TrimSpace(actor) != "" {
		label += " by " + actor
	}
	return label
}

func telegramChatID(value string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid telegram chat ID %q: %w", value, err)
	}
	return id, nil
}
