package httpx

import (
	"net/http"
	"time"
)

const userAgent = "jdkm/1.0"

// RetryTransport wraps an http.RoundTripper with User-Agent injection and
// exponential-backoff retries for transient GET/HEAD failures.
type RetryTransport struct {
	Base       http.RoundTripper
	MaxRetries int
	BaseDelay  time.Duration
}

// NewClient returns an *http.Client configured with proxy support and retries.
func NewClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &RetryTransport{
			Base:       http.DefaultTransport,
			MaxRetries: 3,
			BaseDelay:  400 * time.Millisecond,
		},
	}
}

func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	retries := t.MaxRetries
	if retries <= 0 {
		retries = 1
	}
	delay := t.BaseDelay
	if delay <= 0 {
		delay = 300 * time.Millisecond
	}

	canRetry := req.Method == http.MethodGet || req.Method == http.MethodHead

	var lastResp *http.Response
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-req.Context().Done():
				timer.Stop()
				return nil, req.Context().Err()
			case <-timer.C:
			}
			delay *= 2
		}

		cloned := req.Clone(req.Context())
		if cloned.Header.Get("User-Agent") == "" {
			cloned.Header.Set("User-Agent", userAgent)
		}

		resp, err := base.RoundTrip(cloned)
		if err == nil && !shouldRetryStatus(resp.StatusCode) {
			return resp, nil
		}

		if lastResp != nil && lastResp.Body != nil {
			lastResp.Body.Close()
		}
		lastResp = resp
		lastErr = err

		if !canRetry || attempt == retries {
			break
		}
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
			lastResp = nil
		}
	}
	return lastResp, lastErr
}

func shouldRetryStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}
