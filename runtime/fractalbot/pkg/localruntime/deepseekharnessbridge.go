package localruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	bridgeRetryInitial = 100 * time.Millisecond
	bridgeRetryMaximum = 2 * time.Second
)

// bridgeUnavailableError is deliberately narrow. A rejected delivery is not a
// reason to fall back to CDP: only a socket that cannot be reached may select
// the legacy transport.
type bridgeUnavailableError struct{ err error }

func (e *bridgeUnavailableError) Error() string { return "DeepSeek Harness bridge unavailable" }
func (e *bridgeUnavailableError) Unwrap() error { return e.err }

type deepSeekHarnessBridgeDelivery struct {
	SessionID string `json:"sessionId"`
	Text      string `json:"text"`
	RequestID string `json:"requestId"`
	Mode      string `json:"mode"`
}

type deepSeekHarnessBridgeAccepted struct {
	Accepted      bool   `json:"accepted"`
	Queued        bool   `json:"queued"`
	SessionStatus string `json:"sessionStatus"`
	Delivery      struct {
		RequestID string `json:"requestId"`
		Status    string `json:"status"`
		Turn      *int   `json:"turn"`
		Error     string `json:"error"`
	} `json:"delivery"`
}

type deepSeekHarnessBridgeSession struct {
	Exists bool   `json:"exists"`
	Live   bool   `json:"live"`
	Status string `json:"status"`
}

type deepSeekHarnessBridgeHealth struct {
	OK       bool   `json:"ok"`
	Degraded string `json:"degraded"`
}

type deepSeekHarnessBridgeHTTPError struct {
	Status int
	Code   string
}

func (e *deepSeekHarnessBridgeHTTPError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("DeepSeek Harness bridge returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("DeepSeek Harness bridge returned HTTP %d (%s)", e.Status, e.Code)
}

func (d DeepSeekHarness) bridgeClient() *http.Client {
	if d.bridgeHTTPClient != nil {
		return d.bridgeHTTPClient
	}
	dialer := &net.Dialer{}
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", d.BridgeSocket)
		},
	}}
}

func (d DeepSeekHarness) bridgeRequest(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode DeepSeek Harness bridge request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://dsh-bridge"+path, body)
	if err != nil {
		return fmt.Errorf("build DeepSeek Harness bridge request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.bridgeClient().Do(req)
	if err != nil {
		if isBridgeNetworkUnavailable(err) {
			return &bridgeUnavailableError{err: err}
		}
		return fmt.Errorf("request DeepSeek Harness bridge: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure)
		if resp.StatusCode == http.StatusServiceUnavailable && failure.Error == "bridge_unavailable" {
			return &bridgeUnavailableError{err: &deepSeekHarnessBridgeHTTPError{Status: resp.StatusCode, Code: failure.Error}}
		}
		return &deepSeekHarnessBridgeHTTPError{Status: resp.StatusCode, Code: failure.Error}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode DeepSeek Harness bridge response: %w", err)
	}
	return nil
}

func isBridgeNetworkUnavailable(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

func bridgeRetryDelay(attempt int) time.Duration {
	delay := bridgeRetryInitial
	for i := 0; i < attempt && delay < bridgeRetryMaximum; i++ {
		delay *= 2
	}
	if delay > bridgeRetryMaximum {
		return bridgeRetryMaximum
	}
	return delay
}

func (d DeepSeekHarness) bridgeDeliver(ctx context.Context, target Target, req Request) (deepSeekHarnessBridgeAccepted, error) {
	payload := deepSeekHarnessBridgeDelivery{
		SessionID: target.Session,
		Text:      req.Prompt,
		RequestID: req.Envelope.ID,
		Mode:      "followup",
	}
	var accepted deepSeekHarnessBridgeAccepted
	for attempt := 0; ; attempt++ {
		accepted = deepSeekHarnessBridgeAccepted{}
		err := d.bridgeRequest(ctx, http.MethodPost, "/v1/deliver", payload, &accepted)
		if err == nil {
			if !accepted.Accepted {
				return accepted, errors.New("DeepSeek Harness bridge did not accept delivery")
			}
			return accepted, nil
		}
		var unavailable *bridgeUnavailableError
		if !errors.As(err, &unavailable) {
			return accepted, err
		}
		if ctx.Err() != nil {
			return accepted, unavailable
		}
		timer := time.NewTimer(bridgeRetryDelay(attempt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return accepted, unavailable
		case <-timer.C:
		}
	}
}

func (d DeepSeekHarness) bridgePresence(ctx context.Context, target Target) (Presence, error) {
	var health deepSeekHarnessBridgeHealth
	if err := d.bridgeRequest(ctx, http.MethodGet, "/v1/health", nil, &health); err != nil {
		return Offline, err
	}
	if !health.OK {
		if strings.TrimSpace(health.Degraded) != "" {
			return Degraded, nil
		}
		return Offline, errors.New("DeepSeek Harness bridge health check was not ok")
	}
	var session deepSeekHarnessBridgeSession
	path := "/v1/sessions/" + url.PathEscape(target.Session)
	if err := d.bridgeRequest(ctx, http.MethodGet, path, nil, &session); err != nil {
		return Offline, err
	}
	if !session.Exists {
		return Offline, nil
	}
	return Online, nil
}

func (d DeepSeekHarness) bridgeWaitForCompletion(ctx context.Context, requestID string) (deepSeekHarnessBridgeAccepted, error) {
	for {
		var delivery struct {
			Status string `json:"status"`
			Turn   *int   `json:"turn"`
			Error  string `json:"error"`
		}
		if err := d.bridgeRequest(ctx, http.MethodGet, "/v1/deliveries/"+url.PathEscape(requestID)+"?wait=30s", nil, &delivery); err != nil {
			return deepSeekHarnessBridgeAccepted{}, err
		}
		result := deepSeekHarnessBridgeAccepted{Accepted: true}
		result.Delivery.Status, result.Delivery.Turn, result.Delivery.Error = delivery.Status, delivery.Turn, delivery.Error
		switch delivery.Status {
		case "done":
			return result, nil
		case "failed":
			return result, fmt.Errorf("DeepSeek Harness bridge delivery failed: %s", strings.TrimSpace(delivery.Error))
		case "pending", "queued", "running":
			continue
		default:
			return result, fmt.Errorf("DeepSeek Harness bridge returned an unknown delivery status %q", delivery.Status)
		}
	}
}
