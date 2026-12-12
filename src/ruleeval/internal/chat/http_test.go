package chat

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// server answers each call with the status and body of statuses[call],
// repeating the last, and counts the calls.
func server(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		if r.Header.Get("Authorization") != "Bearer k" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers not sent: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"q":1}` {
			t.Errorf("body = %s", body)
		}
		status := statuses[min(n, len(statuses))-1]
		if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "0")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func client(retries int) *Client {
	return &Client{HTTP: http.DefaultClient, Header: http.Header{"Authorization": {"Bearer k"}}, MaxRetries: retries}
}

func TestPostJSON_RetriesThenSucceeds(t *testing.T) {
	srv, calls := server(t, 429, 503, 200)
	if _, err := client(1).PostJSON(context.Background(), srv.URL, map[string]int{"q": 1}); err == nil {
		t.Fatal("one retry is not enough for three attempts")
	}
	calls.Store(0)
	body, err := client(4).PostJSON(context.Background(), srv.URL, map[string]int{"q": 1})
	if err != nil || string(body) != `{"ok":true}` || calls.Load() != 3 {
		t.Fatalf("body %s err %v calls %d", body, err, calls.Load())
	}
}

func TestPostJSON_NoRetryOnClientError(t *testing.T) {
	srv, calls := server(t, 400)
	_, err := client(4).PostJSON(context.Background(), srv.URL, map[string]int{"q": 1})
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 400 || calls.Load() != 1 {
		t.Fatalf("err %v calls %d", err, calls.Load())
	}
	if !strings.Contains(se.Error(), "HTTP 400") {
		t.Errorf("Error() = %q", se.Error())
	}
	long := (&StatusError{Status: 500, Body: []byte(strings.Repeat("x", 400))}).Error()
	if !strings.HasSuffix(long, "…") || len(long) > 320 {
		t.Errorf("a long body is cut: %q", long)
	}
}

// A response Final marks is returned at once, though its status is
// retryable; the others are still retried.
func TestPostJSON_FinalNotRetried(t *testing.T) {
	srv, calls := server(t, 429, 200)
	c := client(4)
	c.Final = func(se *StatusError) bool { return se.Status == http.StatusTooManyRequests }
	var se *StatusError
	if _, err := c.PostJSON(context.Background(), srv.URL, map[string]int{"q": 1}); !errors.As(err, &se) || se.Status != 429 {
		t.Fatalf("err = %v, want the 429", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
	calls.Store(0)
	c.Final = func(*StatusError) bool { return false }
	if _, err := c.PostJSON(context.Background(), srv.URL, map[string]int{"q": 1}); err != nil || calls.Load() != 2 {
		t.Errorf("err = %v after %d calls, want success after a retry", err, calls.Load())
	}
}

func TestPostJSON_NetworkErrorRetried(t *testing.T) {
	srv, _ := server(t, 200)
	url := srv.URL
	srv.Close()
	start := time.Now()
	_, err := client(1).PostJSON(context.Background(), url, map[string]int{"q": 1})
	if err == nil || time.Since(start) < baseDelay {
		t.Fatalf("err %v after %v; want one retry after the backoff", err, time.Since(start))
	}
}

func TestPostJSON_ContextAndEncoding(t *testing.T) {
	srv, calls := server(t, 500)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for calls.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	if _, err := client(4).PostJSON(ctx, srv.URL, map[string]int{"q": 1}); err == nil {
		t.Error("a cancelled wait must fail")
	}
	if _, err := client(0).PostJSON(context.Background(), srv.URL, make(chan int)); err == nil {
		t.Error("an unencodable body must fail")
	}
	if _, err := client(0).PostJSON(context.Background(), "://bad", map[string]int{"q": 1}); err == nil {
		t.Error("a bad URL must fail")
	}
}

func TestRetryable(t *testing.T) {
	for status, want := range map[int]bool{408: true, 409: true, 429: true, 500: true, 503: true, 400: false, 401: false, 404: false} {
		if got := retryable(&StatusError{Status: status}); got != want {
			t.Errorf("retryable(%d) = %v", status, got)
		}
	}
	if retryable(context.Canceled) || !retryable(errors.New("connection reset")) {
		t.Error("network errors retry, cancellations do not")
	}
}

func TestParseRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want time.Duration
	}{
		{"", -1},
		{"soon", -1},
		{"3", 3 * time.Second},
		{time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat), 0}, // a past date waits nothing
	} {
		if got := parseRetryAfter(tc.in); got != tc.want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// A cancellation while waiting to retry is reported as such, not as the
// failure that was to be retried.
func TestPostJSON_CancelledDuringBackoff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := client(3).PostJSON(ctx, srv.URL, map[string]int{"q": 1})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context's", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("waited %v despite the cancellation", time.Since(start))
	}
}
