package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Retry delays: an exponential backoff from baseDelay, capped at maxDelay,
// unless the response says how long to wait in Retry-After, which is
// honoured up to maxRetryAfter.
const (
	baseDelay     = 500 * time.Millisecond
	maxDelay      = 8 * time.Second
	maxRetryAfter = time.Minute
	// maxBody caps a response body read into memory.
	maxBody = 32 << 20
)

// StatusError is a response with a status other than 2xx, once retries are
// spent.
type StatusError struct {
	// Status is the HTTP status code.
	Status int
	// Body is the response body.
	Body []byte
}

// Error gives the status and the start of the body.
func (e *StatusError) Error() string {
	body := string(e.Body)
	if len(body) > 300 {
		body = body[:300] + "…"
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, body)
}

// Client posts JSON requests and retries those that fail for a reason that
// may pass: a network error, or the statuses 408, 409, 429 and 5xx.
type Client struct {
	// HTTP is the client the requests go through.
	HTTP *http.Client
	// Header is added to every request.
	Header http.Header
	// MaxRetries is the number of retries after the first attempt.
	MaxRetries int
	// Final, when set, reports a failed response that a retry won't fix
	// although its status is retryable, such as a 429 for an exhausted
	// quota: it is returned at once.
	Final func(*StatusError) bool
}

// PostJSON posts body, marshalled, to url and returns the response body of
// the first 2xx response. Once retries are spent it returns a *StatusError
// for the last response, or the network error of the last attempt.
func (c *Client) PostJSON(ctx context.Context, url string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	for attempt := 0; ; attempt++ {
		respBody, retryAfter, err := c.post(ctx, url, payload)
		if err == nil {
			return respBody, nil
		}
		if attempt >= c.MaxRetries || !retryable(err) || c.final(err) || ctx.Err() != nil {
			return nil, err
		}
		delay := min(baseDelay<<attempt, maxDelay)
		if retryAfter >= 0 {
			delay = min(retryAfter, maxRetryAfter)
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// post makes one attempt. retryAfter is the delay a response asked for, or
// -1.
func (c *Client) post(ctx context.Context, url string, payload []byte) (body []byte, retryAfter time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, -1, fmt.Errorf("build request: %w", err)
	}
	for k, vs := range c.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, -1, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, -1, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, parseRetryAfter(resp.Header.Get("Retry-After")), &StatusError{Status: resp.StatusCode, Body: body}
	}
	return body, -1, nil
}

// final reports whether Final marks err as a failure not to retry.
func (c *Client) final(err error) bool {
	var se *StatusError
	return c.Final != nil && errors.As(err, &se) && c.Final(se)
}

// retryable reports whether a failed attempt may succeed if repeated.
func retryable(err error) bool {
	var se *StatusError
	if errors.As(err, &se) {
		switch {
		case se.Status == http.StatusRequestTimeout, se.Status == http.StatusConflict,
			se.Status == http.StatusTooManyRequests, se.Status >= 500:
			return true
		}
		return false
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// parseRetryAfter reads a Retry-After value in seconds or as an HTTP date;
// -1 when it is absent or unreadable.
func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return -1
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return -1
}
