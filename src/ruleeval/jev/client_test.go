package jev

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

const okBody = `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9,"violated":0.04,"not_applicable":0.06}},"N":{"type":"noul","noul":0.25}},"usage":{"input_tokens":428,"output_tokens":73}}`

// newTestClient returns a Client against srv with retries that never sleep.
func newTestClient(t *testing.T, srv *httptest.Server, cfg Config) *Client {
	t.Helper()
	if cfg.APIKey == "" {
		cfg.APIKey = "test-key"
	}
	cfg.BaseURL = srv.URL
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func choiceQuestions() map[string]Question {
	return map[string]Question{
		"R-001": {Type: TypeChoice, Instructions: "Does the code comply?", Criteria: map[string]string{"compliant": "yes", "violated": "no", "not_applicable": "n/a"}},
		"N":     {Type: TypeNoul, Instructions: "Is it new?"},
	}
}

func TestAsk_SendsRequestAndDecodesAnswers(t *testing.T) {
	var got struct {
		Model     string                     `json:"model"`
		State     map[string]string          `json:"state"`
		Questions map[string]json.RawMessage `json:"questions"`
	}
	var auth, ctype, path, method, longCtx string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, ctype, path, method = r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.URL.Path, r.Method
		longCtx = r.Header.Get(HeaderLongContext)
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()

	c := newTestClient(t, srv, Config{})
	resp, err := c.Ask(context.Background(), map[string]string{"diff": "+x"}, choiceQuestions())
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/systemone" {
		t.Errorf("request = %s %s, want POST /v1/systemone", method, path)
	}
	if auth != "Bearer test-key" {
		t.Errorf("Authorization = %q", auth)
	}
	if ctype != "application/json" {
		t.Errorf("Content-Type = %q", ctype)
	}
	if longCtx != "" {
		t.Errorf("small request sent %s = %q", HeaderLongContext, longCtx)
	}
	if got.Model != DefaultModel || got.State["diff"] != "+x" || len(got.Questions) != 2 {
		t.Errorf("request body = %+v", got)
	}
	var q map[string]any
	_ = json.Unmarshal(got.Questions["N"], &q)
	if _, ok := q["criteria"]; ok {
		t.Errorf("noul question without criteria sent criteria: %v", q)
	}

	if resp.Model != "jev-1.14.0" {
		t.Errorf("Model = %q", resp.Model)
	}
	a := resp.Answers["R-001"]
	if a.Type != TypeChoice || a.Choice != "compliant" || a.Probabilities["violated"] != 0.04 || a.Confidence != 0.9 {
		t.Errorf("choice answer = %+v", a)
	}
	if n := resp.Answers["N"]; n.Type != TypeNoul || n.Noul == nil || *n.Noul != 0.25 {
		t.Errorf("noul answer = %+v", n)
	}
	if u := c.Usage(); u.InputTokens != 428 || u.OutputTokens != 73 || u.Requests != 1 {
		t.Errorf("Usage = %+v", u)
	}
}

func TestNew_APIKeyFromEnvironment(t *testing.T) {
	t.Run("JEV_API_KEY first", func(t *testing.T) {
		t.Setenv(EnvAPIKey, "jev")
		t.Setenv(EnvAPIKeyFallback, "typesafe")
		c, err := New(Config{})
		if err != nil {
			t.Fatal(err)
		}
		if c.cfg.APIKey != "jev" {
			t.Errorf("APIKey = %q, want jev", c.cfg.APIKey)
		}
	})
	t.Run("TYPESAFE_API_KEY fallback", func(t *testing.T) {
		t.Setenv(EnvAPIKey, "")
		t.Setenv(EnvAPIKeyFallback, "typesafe")
		c, err := New(Config{})
		if err != nil {
			t.Fatal(err)
		}
		if c.cfg.APIKey != "typesafe" {
			t.Errorf("APIKey = %q, want typesafe", c.cfg.APIKey)
		}
	})
	t.Run("no key is unavailable", func(t *testing.T) {
		t.Setenv(EnvAPIKey, "")
		t.Setenv(EnvAPIKeyFallback, "")
		_, err := New(Config{})
		if !errors.Is(err, ruleeval.ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
		if !strings.Contains(err.Error(), EnvAPIKey) || !strings.Contains(err.Error(), EnvAPIKeyFallback) {
			t.Errorf("err %q does not name both variables", err)
		}
	})
}

func TestNew_RejectsInsecureBaseURL(t *testing.T) {
	if _, err := New(Config{APIKey: "k", BaseURL: "http://example.com"}); err == nil {
		t.Fatal("New accepted a plain-http non-loopback base URL")
	}
}

func TestAsk_RetriesThenSucceeds(t *testing.T) {
	for _, status := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError, 529} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				w.WriteHeader(status)
				return
			}
			_, _ = io.WriteString(w, okBody)
		}))
		c := newTestClient(t, srv, Config{})
		if _, err := c.Ask(context.Background(), "s", choiceQuestions()); err != nil {
			t.Errorf("status %d: %v", status, err)
		}
		if calls.Load() != 2 {
			t.Errorf("status %d: %d calls, want 2", status, calls.Load())
		}
		srv.Close()
	}
}

func TestAsk_GivesUpAfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{MaxRetries: 3})
	_, err := c.Ask(context.Background(), "s", choiceQuestions())
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want a 429 error", err)
	}
	if calls.Load() != 4 {
		t.Errorf("%d calls, want 4 (1 + 3 retries)", calls.Load())
	}
}

func TestAsk_HonoursRetryAfter(t *testing.T) {
	cases := map[string]struct {
		header, value string
		want          time.Duration
	}{
		"seconds":      {"Retry-After", "3", 3 * time.Second},
		"milliseconds": {"retry-after-ms", "1500", 1500 * time.Millisecond},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					w.Header().Set(tc.header, tc.value)
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				_, _ = io.WriteString(w, okBody)
			}))
			defer srv.Close()
			c := newTestClient(t, srv, Config{})
			var slept []time.Duration
			c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
			if _, err := c.Ask(context.Background(), "s", choiceQuestions()); err != nil {
				t.Fatal(err)
			}
			if len(slept) != 1 || slept[0] != tc.want {
				t.Errorf("slept %v, want [%v]", slept, tc.want)
			}
		})
	}
}

func TestBackoff_DoublesUpToMax(t *testing.T) {
	c := &Client{jitter: func() float64 { return 0 }}
	want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
	for i, w := range want {
		if got := c.backoff(i); got != w {
			t.Errorf("backoff(%d) = %v, want %v", i, got, w)
		}
	}
}

func TestAsk_UnauthorizedIsUnavailable(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"detail":"invalid api key"}`)
		}))
		c := newTestClient(t, srv, Config{})
		_, err := c.Ask(context.Background(), "s", choiceQuestions())
		if !errors.Is(err, ruleeval.ErrUnavailable) {
			t.Errorf("status %d: err = %v, want ErrUnavailable", status, err)
		}
		if calls.Load() != 1 {
			t.Errorf("status %d: retried (%d calls)", status, calls.Load())
		}
		srv.Close()
	}
}

func TestAsk_ContextTooLongIsDoesNotFit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"detail":{"type":"max_tokens_exceeded","msg":"request too long"}}`)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	_, err := c.Ask(context.Background(), "s", choiceQuestions())
	if !errors.Is(err, ErrDoesNotFit) {
		t.Fatalf("err = %v, want ErrDoesNotFit", err)
	}
}

func TestAsk_BadRequestCarriesDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"detail":[{"loc":["body","questions"],"msg":"field required","type":"missing"}]}`)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	_, err := c.Ask(context.Background(), "s", choiceQuestions())
	if err == nil || errors.Is(err, ruleeval.ErrUnavailable) || errors.Is(err, ErrDoesNotFit) {
		t.Fatalf("err = %v, want a plain request error", err)
	}
	if !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "field required") {
		t.Errorf("err %q lacks the status or detail", err)
	}
}

func TestAsk_MalformedResponse(t *testing.T) {
	for name, body := range map[string]string{
		"not json":                `<html>`,
		"no model":                `{"answers":{},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"no answers":              `{"model":"jev-1.14.0","usage":{"input_tokens":1,"output_tokens":0}}`,
		"wrong answer":            `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice"}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"missing answer":          `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9}}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"no confidence":           `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"null confidence":         `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":null,"probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"confidence over 1":       `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":1.5,"probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"negative probability":    `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":-0.1}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"noul over 1":             `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"other model":             `{"model":"jev-1.13.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"choice not an option":    `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"maybe","confidence":0.9,"probabilities":{"compliant":0.9,"violated":0.1}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"missing probability key": `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"extra probability key":   `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.8,"maybe":0.2}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"null probability":        `{"model":"jev-1.14.0","answers":{"R-001":{"type":"choice","choice":"compliant","confidence":0.9,"probabilities":{"compliant":0.9,"violated":null}},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
		"type mismatch":           `{"model":"jev-1.14.0","answers":{"R-001":{"type":"noul","noul":0.2},"N":{"type":"noul","noul":0.2}},"usage":{"input_tokens":1,"output_tokens":0}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, body)
			}))
			defer srv.Close()
			c := newTestClient(t, srv, Config{})
			if _, err := c.Ask(context.Background(), "s", choiceQuestions()); !errors.Is(err, ErrMalformed) {
				t.Fatalf("err = %v, want ErrMalformed", err)
			}
		})
	}
}

func TestAsk_LongContextHeader(t *testing.T) {
	var longCtx atomic.Value
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		longCtx.Store(r.Header.Get(HeaderLongContext))
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})

	// One question's share (state + question) over the per-question limit
	// needs the long context even when the request is under its own limit.
	state := strings.Repeat("x", BytesPerToken*(PerQuestionTokens+100))
	if _, err := c.Ask(context.Background(), state, choiceQuestions()); err != nil {
		t.Fatal(err)
	}
	if longCtx.Load() != "true" {
		t.Errorf("%s = %q, want true", HeaderLongContext, longCtx.Load())
	}

	huge := strings.Repeat("x", BytesPerToken*(LongContextTokens+100))
	before := calls.Load()
	_, err := c.Ask(context.Background(), huge, choiceQuestions())
	if !errors.Is(err, ErrDoesNotFit) {
		t.Fatalf("err = %v, want ErrDoesNotFit", err)
	}
	if calls.Load() != before {
		t.Error("a request over the long-context limit was sent")
	}
}

func TestAsk_RejectsEmptyQuestions(t *testing.T) {
	c, err := New(Config{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Ask(context.Background(), "s", nil); err == nil {
		t.Fatal("Ask accepted no questions")
	}
}

func TestAsk_ContextCancelledDuringBackoff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return sleepCtx(ctx, d) }
	if _, err := c.Ask(ctx, "s", choiceQuestions()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestAsk_PayloadTooLargeIsDoesNotFit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); !errors.Is(err, ErrDoesNotFit) {
		t.Fatalf("err = %v, want ErrDoesNotFit", err)
	}
}

func TestAsk_OtherBadRequestIsNotDoesNotFit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"detail":"invalid UTF-8"}`)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	_, err := c.Ask(context.Background(), "s", choiceQuestions())
	if err == nil || errors.Is(err, ErrDoesNotFit) {
		t.Fatalf("err = %v, want a plain request error", err)
	}
}

func TestAsk_RetriesTransportErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	var calls atomic.Int32
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("connection reset")
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d calls, want 2", calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryAfter(t *testing.T) {
	future := time.Now().Add(2 * time.Hour).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	cases := []struct {
		name, header, value string
		want                time.Duration
		hinted              bool
	}{
		{"none", "", "", 0, false},
		{"zero seconds", "Retry-After", "0", 0, true},
		{"zero milliseconds", "retry-after-ms", "0", 0, true},
		{"HTTP date far ahead is capped", "Retry-After", future, maxRetryAfter, true},
		{"HTTP date in the past", "Retry-After", past, 0, true},
		{"unparseable", "Retry-After", "soon", 0, false},
		{"negative milliseconds", "retry-after-ms", "-5", 0, false},
		{"NaN", "Retry-After", "NaN", 0, false},
		{"infinite milliseconds", "retry-after-ms", "Inf", 0, false},
		{"huge seconds are capped", "Retry-After", "1e300", maxRetryAfter, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			if tc.header != "" {
				h.Set(tc.header, tc.value)
			}
			got, hinted := retryAfter(h)
			if got != tc.want || hinted != tc.hinted {
				t.Errorf("retryAfter = %v, %v; want %v, %v", got, hinted, tc.want, tc.hinted)
			}
		})
	}
}

func TestAsk_ZeroRetryAfterRetriesAtOnce(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); err != nil {
		t.Fatal(err)
	}
	if len(slept) != 1 || slept[0] != 0 {
		t.Errorf("slept %v, want [0s]", slept)
	}
}

func TestAsk_RefusesOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat(" ", maxResponseBytes+1))
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); !errors.Is(err, ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed", err)
	}
}

func TestAsk_OversizedErrorKeepsItsClass(t *testing.T) {
	cases := map[int]error{
		http.StatusUnauthorized:          ruleeval.ErrUnavailable,
		http.StatusRequestEntityTooLarge: ErrDoesNotFit,
	}
	for status, want := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, strings.Repeat("x", maxResponseBytes+1))
		}))
		c := newTestClient(t, srv, Config{})
		_, err := c.Ask(context.Background(), "s", choiceQuestions())
		if !errors.Is(err, want) {
			t.Errorf("status %d: err class lost (%.80v), want %v", status, err, want)
		}
		if len(err.Error()) > maxErrorBodyLen+200 {
			t.Errorf("status %d: error not bounded (%d bytes)", status, len(err.Error()))
		}
		srv.Close()
	}
}

func TestNew_RefusesModelAlias(t *testing.T) {
	for _, m := range []string{"jev-latest", "jev-preview", "jev-1.14", "claude-haiku-5-5"} {
		if _, err := New(Config{APIKey: "k", Model: m}); err == nil {
			t.Errorf("New accepted model %q", m)
		}
	}
	if _, err := New(Config{APIKey: "k", Model: "jev-1.13.0"}); err != nil {
		t.Errorf("New refused a versioned model: %v", err)
	}
}

func TestAsk_UnencodableState(t *testing.T) {
	c, err := New(Config{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Ask(context.Background(), func() {}, choiceQuestions()); err == nil {
		t.Fatal("Ask accepted a state that cannot be encoded")
	}
}

func TestModel(t *testing.T) {
	c, err := New(Config{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Model() != DefaultModel {
		t.Errorf("Model = %q, want %q", c.Model(), DefaultModel)
	}
}

func TestOptions(t *testing.T) {
	cases := []struct {
		name     string
		criteria any
		want     int
	}{
		{"string map", map[string]string{"a": "x", "b": "y"}, 2},
		{"any map", map[string]any{"a": "x"}, 1},
		{"unreadable", []string{"a"}, -1},
		{"none", nil, -1},
	}
	for _, tc := range cases {
		got := options(tc.criteria)
		if (got == nil && tc.want != -1) || (got != nil && len(got) != tc.want) {
			t.Errorf("%s: options = %v, want %d", tc.name, got, tc.want)
		}
	}
}

func TestAsk_RejectedResponseStillCountsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"model":"jev-1.13.0","answers":{},"usage":{"input_tokens":5,"output_tokens":2}}`)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); !errors.Is(err, ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed", err)
	}
	if u := c.Usage(); u.InputTokens != 5 || u.OutputTokens != 2 || u.Requests != 1 {
		t.Errorf("Usage = %+v, want the rejected response's usage and 1 request", u)
	}
}

// failingBody yields some bytes, then fails, as a connection reset does.
type failingBody struct{ sent bool }

func (b *failingBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, `{"error":{"type":"max_tok`), nil
	}
	return 0, errors.New("connection reset")
}

func (b *failingBody) Close() error { return nil }

func TestAsk_StatusKeptWhenBodyReadFails(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{http.StatusUnauthorized, ruleeval.ErrUnavailable},
		{http.StatusForbidden, ruleeval.ErrUnavailable},
		{http.StatusRequestEntityTooLarge, ErrDoesNotFit},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.NotFoundHandler())
			defer srv.Close()
			c := newTestClient(t, srv, Config{})
			var calls atomic.Int32
			c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				return &http.Response{StatusCode: tc.status, Status: http.StatusText(tc.status), Header: http.Header{}, Body: &failingBody{}, Request: r}, nil
			})
			_, err := c.Ask(context.Background(), "s", choiceQuestions())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if calls.Load() != 1 {
				t.Errorf("%d calls, want 1: the status is final", calls.Load())
			}
		})
	}
}

func TestAsk_RetriesWhenSuccessBodyReadFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{})
	var calls atomic.Int32
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: &failingBody{}, Request: r}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	if _, err := c.Ask(context.Background(), "s", choiceQuestions()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d calls, want 2", calls.Load())
	}
	if u := c.Usage(); u.Requests != 1 {
		t.Errorf("Usage = %+v, want 1 request", u)
	}
}
