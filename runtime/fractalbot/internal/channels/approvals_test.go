package channels

import (
	"context"
	"testing"
	"time"
)

func TestApprovalCardsAndCallbacks(t *testing.T) {
	card := ApprovalCard{ApprovalID: "apr_123", Summary: "Deploy production", Status: "pending", ExpiresAt: time.Date(2026, 12, 7, 12, 30, 0, 0, time.UTC)}
	feishu := BuildFeishuApprovalCard(card)
	elements := feishu["elements"].([]any)
	if len(elements) != 3 {
		t.Fatalf("feishu elements=%#v", elements)
	}
	feishuCB, err := ParseFeishuApprovalCallback(map[string]any{"approval_id": "apr_123", "decision": "approved"}, "ou_alice", "oc_chat", "om_msg")
	if err != nil || feishuCB.Decision != "approved" || feishuCB.Actor != "ou_alice" || feishuCB.ChatID != "oc_chat" {
		t.Fatalf("feishu callback=%+v err=%v", feishuCB, err)
	}

	keyboard := BuildTelegramApprovalKeyboard(card)
	row := keyboard["inline_keyboard"].([][]any)[0]
	data := row[0].(map[string]any)["callback_data"].(string)
	telegramCB, err := ParseTelegramApprovalCallback(data, "42", "123", "99")
	if err != nil || telegramCB.ApprovalID != "apr_123" || telegramCB.Decision != "approved" || telegramCB.Actor != "42" {
		t.Fatalf("telegram callback=%+v err=%v", telegramCB, err)
	}
	if _, err := ParseTelegramApprovalCallback("wrong", "42", "123", "99"); err == nil {
		t.Fatal("expected malformed callback error")
	}
}

func TestResolvedCardsRemoveButtons(t *testing.T) {
	card := ApprovalCard{ApprovalID: "apr_123", Summary: "Deploy", Status: "rejected", Actor: "42", ExpiresAt: time.Now().UTC()}
	if got := BuildTelegramApprovalKeyboard(card)["inline_keyboard"].([][]any); len(got) != 0 {
		t.Fatalf("resolved keyboard=%#v", got)
	}
	if got := BuildTelegramApprovalText(card); got != "FractalBot approval: Rejected by 42\nDeploy" {
		t.Fatalf("text=%q", got)
	}
}

func TestTelegramApprovalCallbackRoutesAuthorizedButton(t *testing.T) {
	bot, err := NewTelegramBot("test-token", []int64{7}, 0, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got ApprovalCallback
	bot.SetApprovalCallbackHandler(func(_ context.Context, callback ApprovalCallback) error {
		got = callback
		return nil
	})
	bot.handleUpdate(telegramUpdate{CallbackQuery: &telegramCallbackQuery{
		From:    &TelegramUser{ID: 7},
		Message: &TelegramMessage{MessageID: 99, Chat: &TelegramChat{ID: 42, Type: "private"}},
		Data:    "fractalbot:approval:apr_123:rejected",
	}})
	if got.Channel != "telegram" || got.ApprovalID != "apr_123" || got.Decision != "rejected" || got.Actor != "7" || got.ChatID != "42" {
		t.Fatalf("callback=%+v", got)
	}
}
