package localruntime

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fakeHarnessBridge(t *testing.T, handler http.Handler) string {
	t.Helper()
	socket := filepath.Join(shortUnixSocketDir(t), "fractalbot.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})
	return socket
}

// macOS limits Unix-domain socket paths to 104 bytes, while testing.T's
// default temporary path often exceeds that limit on CI.
func shortUnixSocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "fb-dsh-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDeepSeekHarnessBridgeQueuesRunningTurn(t *testing.T) {
	var deliveries atomic.Int32
	socket := fakeHarnessBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/deliver":
			var request deepSeekHarnessBridgeDelivery
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request.Mode != "followup" || request.SessionID != "session-12345678-1234-1234-1234-123456789abc" {
				t.Fatalf("delivery: %+v", request)
			}
			deliveries.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accepted": true, "queued": true, "sessionStatus": "running",
				"delivery": map[string]any{"requestId": request.RequestID, "status": "queued"},
			})
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/sessions/session-12345678-1234-1234-1234-123456789abc":
			_ = json.NewEncoder(w).Encode(map[string]any{"exists": true, "live": true, "status": "running"})
		default:
			http.NotFound(w, r)
		}
	}))
	d := DeepSeekHarness{BridgeSocket: socket, Timeout: time.Second}
	target := Target{Session: "session-12345678-1234-1234-1234-123456789abc"}
	req := request("owner message during compaction")
	req.Envelope.ID = "bridge-test"
	result := d.Deliver(context.Background(), target, req)
	if result.Status != Queued || !result.CompletionPending || result.Err != nil || deliveries.Load() != 1 {
		t.Fatalf("delivery: %+v calls=%d", result, deliveries.Load())
	}
	if got := d.Presence(context.Background(), target); got != Online {
		t.Fatalf("presence: %s", got)
	}
	if caps := d.Capabilities(); !caps.WakesIdle || !caps.PresenceKnown || !caps.CompletionAware || caps.DurableQueue {
		t.Fatalf("capabilities: %+v", caps)
	}
}

func TestDeepSeekHarnessBridgeRetriesUnavailableSocket(t *testing.T) {
	dir := shortUnixSocketDir(t)
	socket := filepath.Join(dir, "fractalbot.sock")
	started := make(chan struct{})
	go func() {
		time.Sleep(150 * time.Millisecond)
		listener, err := net.Listen("unix", socket)
		if err != nil {
			return
		}
		close(started)
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/v1/deliver":
				_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true, "queued": false, "sessionStatus": "idle", "delivery": map[string]any{"status": "pending"}})
			default:
				http.NotFound(w, r)
			}
		})}
		_ = server.Serve(listener)
	}()
	d := DeepSeekHarness{BridgeSocket: socket, Timeout: 3 * time.Second}
	result := d.Deliver(context.Background(), Target{Session: "session-12345678-1234-1234-1234-123456789abc"}, request("retry once bridge starts"))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("fake bridge did not start")
	}
	if result.Status != Delivered || !result.CompletionPending || result.Err != nil {
		t.Fatalf("retry delivery: %+v", result)
	}
}

func TestDeepSeekHarnessBridgeAssignReportsTerminalFailure(t *testing.T) {
	socket := fakeHarnessBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/deliver":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accepted": true, "queued": false, "sessionStatus": "running",
				"delivery": map[string]any{"status": "running"},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/deliveries/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "failed", "turn": 62, "error": "error"})
		default:
			http.NotFound(w, r)
		}
	}))
	d := DeepSeekHarness{BridgeSocket: socket, Timeout: 40 * time.Millisecond, CompletionTimeout: time.Second}
	target := Target{Session: "session-12345678-1234-1234-1234-123456789abc"}
	req := request("report the failed turn")
	accepted := d.Deliver(context.Background(), target, req)
	if accepted.Status != Delivered || !accepted.CompletionPending || accepted.Err != nil {
		t.Fatalf("assign must return after bridge acceptance: %+v", accepted)
	}
	result := d.WaitForCompletion(context.Background(), target, req)
	if result.Status != Failed || result.Err == nil || !strings.Contains(result.Err.Error(), "delivery failed") {
		t.Fatalf("completion watcher must surface a failed terminal delivery: %+v", result)
	}
	if !strings.Contains(result.Location, "turn 62") {
		t.Fatalf("failed delivery location: %q", result.Location)
	}
}

func TestDeepSeekHarnessBridgeHealthDegradesPresence(t *testing.T) {
	socket := fakeHarnessBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "degraded": "turn-fast-fail"})
	}))
	d := DeepSeekHarness{BridgeSocket: socket}
	if got := d.Presence(context.Background(), Target{Session: "session-12345678-1234-1234-1234-123456789abc"}); got != Degraded {
		t.Fatalf("presence = %q, want degraded", got)
	}
}

func TestDeepSeekHarnessBridgeRejectDoesNotFallBackToCDP(t *testing.T) {
	var cdpCalls atomic.Int32
	cdp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdpCalls.Add(1)
		http.Error(w, "CDP must not receive a bridge rejection", http.StatusInternalServerError)
	}))
	defer cdp.Close()
	socket := fakeHarnessBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/deliver" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "prompt_rejected"})
	}))
	d := DeepSeekHarness{BridgeSocket: socket, CDPEndpoint: cdp.URL, Timeout: time.Second}
	result := d.Deliver(context.Background(), Target{Session: "session-12345678-1234-1234-1234-123456789abc"}, request("do not use CDP"))
	if result.Status != Failed || result.Err == nil || cdpCalls.Load() != 0 {
		t.Fatalf("bridge rejection must be terminal, result=%+v cdpCalls=%d", result, cdpCalls.Load())
	}
}

func TestDeepSeekHarnessBridgeHeartbeatCompletionUsesSeparateTimeout(t *testing.T) {
	socket := fakeHarnessBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/deliver":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accepted": true, "queued": false, "sessionStatus": "idle",
				"delivery": map[string]any{"status": "pending"},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/deliveries/"):
			// Keep this longer than the short accept timeout. A heartbeat must
			// still wait for its own completion timeout after acceptance.
			time.Sleep(100 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "done", "turn": 12})
		default:
			http.NotFound(w, r)
		}
	}))
	d := DeepSeekHarness{BridgeSocket: socket, Timeout: 40 * time.Millisecond, CompletionTimeout: 500 * time.Millisecond}
	if got := (DeepSeekHarness{}).completionTimeout(); got != 45*time.Minute {
		t.Fatalf("default completion timeout: %s", got)
	}
	req := request("long scheduled work")
	req.Mode = HeartbeatRun
	started := time.Now()
	result := d.Deliver(context.Background(), Target{Session: "session-12345678-1234-1234-1234-123456789abc"}, req)
	if result.Status != Completed || result.Err != nil {
		t.Fatalf("heartbeat completion: %+v", result)
	}
	if elapsed := time.Since(started); elapsed < 80*time.Millisecond {
		t.Fatalf("completion returned before its delayed terminal state: %s", elapsed)
	}
}
