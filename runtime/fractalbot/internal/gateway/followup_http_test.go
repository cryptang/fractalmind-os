package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFollowupAPIDeliversOnceThroughRuntime(t *testing.T) {
	server, adapter, err := newTestServerWith(t)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/followups", server.handleFollowups)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	body := `{"at":"2000-01-01T00:00:00Z","agent":"cloudbank","prompt":"recheck the long job","dedupe_key":"job-1"}`
	post := func() followupResponse {
		t.Helper()
		response, err := http.Post(ts.URL+"/api/v1/followups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(response.Body)
			t.Fatalf("schedule status=%d body=%s", response.StatusCode, raw)
		}
		var payload followupResponse
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	first := post()
	second := post()
	if first.Timer == nil || second.Timer == nil || first.Timer.ID != second.Timer.ID || !second.Deduped {
		t.Fatalf("dedupe: %#v %#v", first, second)
	}

	server.followups.Poll(context.Background())
	server.followups.Poll(context.Background())
	adapter.mu.Lock()
	n := len(adapter.got)
	var prompt string
	var source, coalesce string
	if n > 0 {
		prompt = adapter.got[0].Prompt
		source = adapter.got[0].Envelope.Source
		coalesce = adapter.got[0].Envelope.CoalesceKey
	}
	adapter.mu.Unlock()
	if n != 1 || prompt != "recheck the long job" || source != "followup" || coalesce != "followup:"+first.Timer.ID {
		t.Fatalf("deliveries=%d prompt=%q source=%q coalesce=%q", n, prompt, source, coalesce)
	}

	cancelBody := `{"agent":"cloudbank","dedupe_key":"job-1"}`
	cancelReq, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/followups", strings.NewReader(cancelBody))
	if err != nil {
		t.Fatal(err)
	}
	cancelReq.Header.Set("Content-Type", "application/json")
	cancelResp, err := http.DefaultClient.Do(cancelReq)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelResp.Body.Close()
	if cancelResp.StatusCode != http.StatusNotFound {
		raw, _ := io.ReadAll(cancelResp.Body)
		t.Fatalf("cancel done timer status=%d body=%s", cancelResp.StatusCode, raw)
	}
}

func TestFollowupCancelBeforeDue(t *testing.T) {
	server, adapter, err := newTestServerWith(t)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/followups", strings.NewReader(`{"at":"2099-01-01T00:00:00Z","agent":"ops","prompt":"later"}`))
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	server.handleFollowups(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body.String())
	}
	var scheduled followupResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &scheduled); err != nil {
		t.Fatal(err)
	}
	cancel := httptest.NewRequest(http.MethodDelete, "/api/v1/followups", strings.NewReader(`{"id":"`+scheduled.Timer.ID+`"}`))
	cancel.RemoteAddr = "127.0.0.1:1234"
	cancelRec := httptest.NewRecorder()
	server.handleFollowups(cancelRec, cancel)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", cancelRec.Code, cancelRec.Body.String())
	}
	server.followups.Poll(context.Background())
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	if len(adapter.got) != 0 {
		t.Fatalf("cancelled timer delivered: %+v", adapter.got)
	}
}

func TestFollowupRejectsUnknownAgentAndRemoteClient(t *testing.T) {
	server, err := newTestServer(t)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/followups", strings.NewReader(`{"delay":"1s","agent":"missing","prompt":"x"}`))
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	server.handleFollowups(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown agent: %d %s", rec.Code, rec.Body.String())
	}
	remote := httptest.NewRequest(http.MethodGet, "/api/v1/followups", nil)
	remote.RemoteAddr = "8.8.8.8:9"
	remoteRec := httptest.NewRecorder()
	server.handleFollowups(remoteRec, remote)
	if remoteRec.Code != http.StatusForbidden {
		t.Fatalf("remote: %d", remoteRec.Code)
	}
}
