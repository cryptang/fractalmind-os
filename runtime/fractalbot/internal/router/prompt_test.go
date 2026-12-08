package router

import "testing"

func TestInboundEnvelopeCarriesThreadID(t *testing.T) {
	env := inboundEnvelope("xiaoyi", map[string]interface{}{
		"channel":   "telegram",
		"chat_id":   "chat-1",
		"thread_id": "topic-42",
		"thread_ts": "",
	})
	if env.ThreadID != "topic-42" || env.ThreadTS != "" {
		t.Fatalf("thread metadata: %+v", env)
	}
}
