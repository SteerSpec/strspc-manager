// Package jev is a client for TypeSafe's Jev model (System One API,
// https://docs.typesafe.ai). Jev answers typed questions (choice, noul, ...)
// about a state, with a probability for each answer, and never generates
// text: it gives no explanation and no evidence. The triage provider uses it
// to clear rules before the main evaluator judges the rest.
package jev

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SteerSpec/strspc-manager/src/internal/httpsonly"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// Defaults and limits.
const (
	// DefaultModel is the Jev model called when Config.Model is empty. It is
	// a versioned ID, never an alias such as jev-latest: an alias moves when
	// a release ships, which would change verdicts under the same cache key.
	DefaultModel = "jev-1.14.0"
	// DefaultBaseURL is the System One API.
	DefaultBaseURL = "https://api.typesafe.ai"
	// DefaultMaxRetries is the number of retries after the first attempt
	// when Config.MaxRetries is zero, as in TypeSafe's SDKs.
	DefaultMaxRetries = 2

	// EnvAPIKey is the environment variable consulted first when
	// Config.APIKey is empty.
	EnvAPIKey = "JEV_API_KEY"
	// EnvAPIKeyFallback is consulted when EnvAPIKey is empty too; it is the
	// variable TypeSafe's own SDKs read.
	EnvAPIKeyFallback = "TYPESAFE_API_KEY"

	// HeaderLongContext raises Jev's context limits to LongContextTokens.
	HeaderLongContext = "TypeSafe-Danger-Zone-Long-Context"

	// PerRequestTokens is Jev's default limit for the state and all the
	// questions of a request.
	PerRequestTokens = 64_000
	// PerQuestionTokens is Jev's default limit for the state and one
	// question.
	PerQuestionTokens = 32_000
	// LongContextTokens is both limits with HeaderLongContext.
	LongContextTokens = 262_000
	// BytesPerToken is the conservative estimate of bytes per token used to
	// size a request before sending it (as the Claude provider counts).
	BytesPerToken = 2

	systemOnePath   = "/v1/systemone"
	backoffInitial  = 500 * time.Millisecond
	backoffMax      = 5 * time.Second
	backoffJitter   = 0.25
	maxRetryAfter   = time.Minute
	maxErrorBodyLen = 4096
)

// Question types.
const (
	// TypeChoice asks Jev to pick one option of Criteria.
	TypeChoice = "choice"
	// TypeNoul asks Jev for the probability that a statement is true.
	TypeNoul = "noul"
)

// Sentinel errors, wrapped with context; test with errors.Is.
var (
	// ErrDoesNotFit is returned when a request is too long for Jev, even
	// with the long context: estimated before sending, or refused by the
	// API.
	ErrDoesNotFit = errors.New("jev: request too long for the model context")
	// ErrMalformed is returned when a response is not the expected JSON.
	ErrMalformed = errors.New("jev: malformed response")
)

// Config configures the Client. Zero fields take the defaults.
type Config struct {
	// APIKey defaults to $JEV_API_KEY, then $TYPESAFE_API_KEY.
	APIKey string
	// Model is the Jev model ID; DefaultModel when empty.
	Model string
	// BaseURL is the API endpoint; DefaultBaseURL when empty. It must be
	// https, or http to a loopback host.
	BaseURL string
	// MaxRetries is the number of retries on 408, 429, 5xx and transport
	// errors.
	MaxRetries int
	// HTTPClient overrides the transport (tests). The client uses a copy
	// that refuses redirects to an insecure URL.
	HTTPClient *http.Client
}

// Question is one question of a request. Criteria is a map of option names
// to descriptions for a choice question, and optional for a noul question.
type Question struct {
	// Type is TypeChoice or TypeNoul.
	Type string `json:"type"`
	// Instructions is the question itself: text, an object or an array.
	Instructions any `json:"instructions,omitempty"`
	// Criteria describes the options (choice) or what true and false mean
	// (noul).
	Criteria any `json:"criteria,omitempty"`
}

// Answer is Jev's answer to one question. Choice, Confidence and
// Probabilities are set for a choice question, Noul for a noul question.
type Answer struct {
	// Type is the type of the question answered.
	Type string `json:"type"`
	// Choice is the option picked.
	Choice string `json:"choice,omitempty"`
	// Confidence is Jev's certainty in Choice, from 0 to 1.
	Confidence float64 `json:"confidence,omitempty"`
	// Probabilities gives every option's probability.
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	// Noul is the probability that the statement is true.
	Noul *float64 `json:"noul,omitempty"`
}

// Usage is the token count of one response.
type Usage struct {
	// InputTokens counts the tokens read, which are billed.
	InputTokens int64 `json:"input_tokens"`
	// OutputTokens counts the tokens answered, which are not billed.
	OutputTokens int64 `json:"output_tokens"`
}

// Response is Jev's response: the versioned model that answered and an
// answer per question name.
type Response struct {
	// Model is the versioned model ID that answered.
	Model string `json:"model"`
	// Answers maps each question name to its answer.
	Answers map[string]Answer `json:"answers"`
	// Usage counts the tokens of the request.
	Usage Usage `json:"usage"`
}

type request struct {
	Model     string              `json:"model"`
	State     any                 `json:"state"`
	Questions map[string]Question `json:"questions"`
}

// Client calls the System One API. It is safe for concurrent use.
type Client struct {
	cfg  Config
	http *http.Client

	// sleep waits between retries; jitter returns a number in [0, 1).
	// Tests replace both.
	sleep  func(context.Context, time.Duration) error
	jitter func() float64

	mu    sync.Mutex
	usage ruleeval.Usage
}

var _ ruleeval.UsageReporter = (*Client)(nil)

// New creates a Client. It fails with ruleeval.ErrUnavailable when no API
// key is configured.
func New(cfg Config) (*Client, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv(EnvAPIKey)
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv(EnvAPIKeyFallback)
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("%w: no Jev API key (set %s or %s)", ruleeval.ErrUnavailable, EnvAPIKey, EnvAPIKeyFallback)
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if err := httpsonly.Validate(cfg.BaseURL); err != nil {
		return nil, fmt.Errorf("jev: base URL: %w", err)
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = DefaultMaxRetries
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{
		cfg:    cfg,
		http:   httpsonly.Client(hc, 0),
		sleep:  sleepCtx,
		jitter: rand.Float64,
	}, nil
}

// Model returns the configured model ID.
func (c *Client) Model() string { return c.cfg.Model }

// Usage returns the tokens and requests consumed so far.
func (c *Client) Usage() ruleeval.Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}

// Ask sends the questions about state in one request and returns Jev's
// answers. Every question is judged in isolation against the same state. A
// request too long for the default limits is sent with HeaderLongContext;
// one too long even for that fails with ErrDoesNotFit without being sent.
func (c *Client) Ask(ctx context.Context, state any, questions map[string]Question) (*Response, error) {
	if len(questions) == 0 {
		return nil, errors.New("jev: no questions to ask")
	}
	body, err := json.Marshal(request{Model: c.cfg.Model, State: state, Questions: questions})
	if err != nil {
		return nil, fmt.Errorf("jev: encode request: %w", err)
	}
	long, err := needsLongContext(body, state, questions)
	if err != nil {
		return nil, err
	}

	for attempt := 0; ; attempt++ {
		resp, wait, err := c.send(ctx, body, long)
		if err == nil {
			c.mu.Lock()
			c.usage.InputTokens += resp.Usage.InputTokens
			c.usage.OutputTokens += resp.Usage.OutputTokens
			c.usage.Requests++
			c.mu.Unlock()
			return resp, nil
		}
		var re *retryable
		if !errors.As(err, &re) || attempt >= c.cfg.MaxRetries {
			if re != nil {
				return nil, re.err
			}
			return nil, err
		}
		if wait <= 0 {
			wait = c.backoff(attempt)
		}
		if err := c.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// retryable marks a failure worth another attempt.
type retryable struct{ err error }

func (r *retryable) Error() string { return r.err.Error() }
func (r *retryable) Unwrap() error { return r.err }

// send makes one attempt. A retryable failure is wrapped in *retryable,
// with the wait the server asked for, if any.
func (c *Client) send(ctx context.Context, body []byte, long bool) (*Response, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+systemOnePath, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("jev: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	if long {
		req.Header.Set(HeaderLongContext, "true")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, &retryable{fmt.Errorf("jev: %w", err)}
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, 0, &retryable{fmt.Errorf("jev: read response: %w", err)}
	}

	switch s := res.StatusCode; {
	case s == http.StatusOK:
		resp, err := decode(data)
		return resp, 0, err
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return nil, 0, fmt.Errorf("%w: jev: %s", ruleeval.ErrUnavailable, statusError(res, data))
	case s == http.StatusRequestTimeout || s == http.StatusTooManyRequests || s >= 500:
		return nil, retryAfter(res.Header), &retryable{fmt.Errorf("jev: %s", statusError(res, data))}
	case s == http.StatusBadRequest && tooLong(data):
		return nil, 0, fmt.Errorf("%w: %s", ErrDoesNotFit, statusError(res, data))
	case s == http.StatusRequestEntityTooLarge:
		return nil, 0, fmt.Errorf("%w: %s", ErrDoesNotFit, statusError(res, data))
	default:
		return nil, 0, fmt.Errorf("jev: %s", statusError(res, data))
	}
}

// decode parses a 200 response and checks every answer has the fields of
// its type.
func decode(data []byte) (*Response, error) {
	var resp Response
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if resp.Model == "" || resp.Answers == nil {
		return nil, fmt.Errorf("%w: missing model or answers", ErrMalformed)
	}
	for name, a := range resp.Answers {
		switch {
		case a.Type == TypeChoice && a.Choice != "" && len(a.Probabilities) > 0:
		case a.Type == TypeNoul && a.Noul != nil:
		default:
			return nil, fmt.Errorf("%w: answer %q of type %q lacks its fields", ErrMalformed, name, a.Type)
		}
	}
	return &resp, nil
}

// needsLongContext estimates the request's tokens: it needs the long
// context when the whole request, or the state with any one question, is
// over the default limits, and does not fit at all over LongContextTokens.
func needsLongContext(body []byte, state any, questions map[string]Question) (bool, error) {
	total := estimateTokens(len(body))
	if total > LongContextTokens {
		return false, fmt.Errorf("%w: about %d tokens, over %d", ErrDoesNotFit, total, LongContextTokens)
	}
	if total > PerRequestTokens {
		return true, nil
	}
	s, err := json.Marshal(state)
	if err != nil {
		return false, fmt.Errorf("jev: encode state: %w", err)
	}
	for _, q := range questions {
		qb, err := json.Marshal(q)
		if err != nil {
			return false, fmt.Errorf("jev: encode question: %w", err)
		}
		if estimateTokens(len(s)+len(qb)) > PerQuestionTokens {
			return true, nil
		}
	}
	return false, nil
}

func estimateTokens(n int) int { return (n + BytesPerToken - 1) / BytesPerToken }

// tooLong reports whether a 400 body says the context was exceeded.
func tooLong(data []byte) bool {
	s := strings.ToLower(string(data))
	return strings.Contains(s, "max_tokens_exceeded") || strings.Contains(s, "too long")
}

func statusError(res *http.Response, data []byte) string {
	detail := strings.TrimSpace(string(data))
	if len(detail) > maxErrorBodyLen {
		detail = detail[:maxErrorBodyLen] + "…"
	}
	if detail == "" {
		return res.Status
	}
	return res.Status + ": " + detail
}

// retryAfter returns the wait a response asks for through retry-after-ms or
// Retry-After (seconds or an HTTP date), capped at maxRetryAfter; 0 when
// none.
func retryAfter(h http.Header) time.Duration {
	var d time.Duration
	if v := h.Get("retry-after-ms"); v != "" {
		if ms, err := strconv.ParseFloat(v, 64); err == nil && ms > 0 {
			d = time.Duration(ms * float64(time.Millisecond))
		}
	} else if v := h.Get("Retry-After"); v != "" {
		if s, err := strconv.ParseFloat(v, 64); err == nil && s > 0 {
			d = time.Duration(s * float64(time.Second))
		} else if t, err := http.ParseTime(v); err == nil {
			d = time.Until(t)
		}
	}
	if d < 0 {
		return 0
	}
	return min(d, maxRetryAfter)
}

// backoff returns the wait before retry attempt+1: backoffInitial doubled
// each attempt up to backoffMax, less up to backoffJitter of it at random.
func (c *Client) backoff(attempt int) time.Duration {
	d := backoffInitial << min(attempt, 10)
	d = min(d, backoffMax)
	return d - time.Duration(float64(d)*backoffJitter*c.jitter())
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
