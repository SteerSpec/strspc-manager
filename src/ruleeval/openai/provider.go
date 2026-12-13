// Package openai implements ruleeval.Provider and ruleeval.BatchProvider on
// top of the OpenAI Chat Completions API. Through Config.BaseURL it also
// covers an endpoint with the same contract, POST {BaseURL}/chat/completions
// with a Bearer key, such as a local proxy. Azure OpenAI's deployment paths,
// api-version parameter and api-key header are not supported.
//
// The evaluation follows the claude provider's contract (see package
// ruleeval/internal/chat): verdicts keyed by rule id, then one detail
// request per violated rule that confirms or withdraws it. Every request
// sends its JSON Schema as a strict response_format and quotes it in a
// strict JSON instruction, for an endpoint that ignores response_format; a
// reply that is not the JSON asked for is asked again once. An endpoint that
// refuses response_format as unsupported with a 400 gets the request again
// without it, and the provider sends none from then on (SchemaEnforced); a
// schema it finds invalid fails the request.
//
// Requests are retried on network errors, 408, 409, 429 and 5xx, honouring
// Retry-After. Credential errors (401, 403), an unknown model (404) and an
// exhausted quota (429 insufficient_quota) are reported as
// ruleeval.ErrUnavailable, the quota without retrying.
package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SteerSpec/strspc-manager/src/internal/httpsonly"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/chat"
)

// Defaults applied when the corresponding Config field is zero.
const (
	// DefaultModel is the model called when Config.Model is empty. The live
	// tests (.github/workflows/live.yml) confirmed it, with strict schemas.
	DefaultModel = "gpt-6-luna"
	// DefaultBaseURL is the OpenAI API.
	DefaultBaseURL = "https://api.openai.com/v1"
	// EnvAPIKey is the environment variable consulted for the OpenAI key
	// when Config.APIKey is empty.
	EnvAPIKey = "OPENAI_API_KEY"

	// DefaultMaxTokens caps the response size, reasoning included, when
	// Config.MaxTokens is zero.
	DefaultMaxTokens = 8192
	// DefaultMaxInputTokens is the per-request input budget, which drives
	// diff chunking, when Config.MaxInputTokens is zero.
	DefaultMaxInputTokens = 100000
	// DefaultMaxRulesPerRequest bounds how many rules share one request
	// when Config.MaxRulesPerRequest is zero.
	DefaultMaxRulesPerRequest = 40
	// DefaultConcurrency is the number of concurrent requests within one
	// batch when Config.Concurrency is zero.
	DefaultConcurrency = 3
	// DefaultMaxRetries is the number of retries when Config.MaxRetries is
	// zero.
	DefaultMaxRetries = 4

	// responseHeaderTimeout bounds the wait for a response's headers; there
	// is no overall timeout, so long responses are not cut off.
	responseHeaderTimeout = 10 * time.Minute
)

// Sentinel errors, shared with the other chat providers; test with
// errors.Is.
var (
	// ErrRefused is returned when the model declines to answer.
	ErrRefused = chat.ErrRefused
	// ErrTruncated is returned when the reply hit MaxTokens.
	ErrTruncated = chat.ErrTruncated
	// ErrMalformed is returned when a reply, asked again once, is still not
	// the JSON asked for.
	ErrMalformed = chat.ErrMalformed
	// ErrContextExceeded is returned when a request did not fit the model's
	// context window.
	ErrContextExceeded = chat.ErrContextExceeded
)

// validEfforts are the reasoning efforts accepted, those of the claude
// provider. Not every model takes every one; the API refuses those it
// does not.
var validEfforts = map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// Config configures the provider. Zero fields take the defaults.
type Config struct {
	// APIKey defaults to $OPENAI_API_KEY.
	APIKey string
	// Model is the model to call; empty for DefaultModel.
	Model string
	// BaseURL is the API root the path /chat/completions is appended to;
	// empty for DefaultBaseURL. It must be https, or http to a loopback
	// host.
	BaseURL string
	// Effort is the reasoning effort, one of low | medium | high | xhigh |
	// max; empty leaves it to the model and sends none.
	Effort string
	// MaxTokens is the response token cap, reasoning included.
	MaxTokens int64
	// MaxInputTokens is the budget per request; it drives diff chunking.
	MaxInputTokens int
	// MaxRulesPerRequest bounds how many rules share a single request.
	MaxRulesPerRequest int
	// Concurrency is the number of concurrent requests within one batch.
	Concurrency int
	// MaxRetries is the number of retries of a failed request; negative for
	// none.
	MaxRetries int

	// HTTPClient overrides the transport (tests use a record/replay one).
	// The provider uses a copy that refuses redirects to a non-https,
	// non-loopback URL.
	HTTPClient *http.Client
}

// Provider evaluates rules over the Chat Completions API. It is safe for
// concurrent use.
type Provider struct {
	*chat.Provider
	t *transport
}

// SchemaEnforced reports whether the endpoint still receives the response
// schema as response_format. It turns false, for good, once the endpoint
// refused it as unsupported: replies are then held to the schema by the
// prompt and the provider's own checks only.
func (p *Provider) SchemaEnforced() bool { return !p.t.noSchema.Load() }

// The capabilities the Evaluator and strspc-CLI look for.
var (
	_ ruleeval.Auditor         = (*Provider)(nil)
	_ ruleeval.BatchProvider   = (*Provider)(nil)
	_ ruleeval.UsageReporter   = (*Provider)(nil)
	_ ruleeval.Describer       = (*Provider)(nil)
	_ ruleeval.RuleGrouper     = (*Provider)(nil)
	_ ruleeval.ConflictChecker = (*Provider)(nil)
)

// name is the provider's name in errors and in its identity.
const name = "openai"

// New creates a Provider for the OpenAI API or an OpenAI-compatible
// endpoint. It fails with ruleeval.ErrUnavailable when no API key is
// configured, and with a plain error for an invalid effort or endpoint.
func New(cfg Config) (*Provider, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv(EnvAPIKey)
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("%w: no API key (set %s or evaluator.api_key)", ruleeval.ErrUnavailable, EnvAPIKey)
	}
	if cfg.Effort != "" && !validEfforts[cfg.Effort] {
		return nil, fmt.Errorf("%s: invalid effort %q (want low, medium, high, xhigh or max)", name, cfg.Effort)
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := httpsonly.Validate(cfg.BaseURL); err != nil {
		return nil, fmt.Errorf("%s: base URL: %w", name, err)
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = DefaultMaxTokens
	}
	if cfg.MaxInputTokens <= 0 {
		cfg.MaxInputTokens = DefaultMaxInputTokens
	}
	if cfg.MaxRulesPerRequest <= 0 {
		cfg.MaxRulesPerRequest = DefaultMaxRulesPerRequest
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = DefaultConcurrency
	}
	switch {
	case cfg.MaxRetries == 0:
		cfg.MaxRetries = DefaultMaxRetries
	case cfg.MaxRetries < 0:
		cfg.MaxRetries = 0
	}

	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.APIKey)
	t := &transport{
		cfg: cfg,
		url: strings.TrimSuffix(cfg.BaseURL, "/") + "/chat/completions",
		client: chat.Client{
			HTTP:       httpsonly.Client(httpClient(cfg.HTTPClient), 0),
			Header:     header,
			MaxRetries: cfg.MaxRetries,
			Final:      quotaExhausted,
		},
	}
	effort := cfg.Effort
	if effort == "" {
		effort = "default"
	}
	return &Provider{chat.New(chat.Config{
		Name:               name,
		Model:              cfg.Model,
		Identity:           "/effort=" + effort,
		MaxInputTokens:     cfg.MaxInputTokens,
		MaxRulesPerRequest: cfg.MaxRulesPerRequest,
		MaxTokens:          cfg.MaxTokens,
		Concurrency:        cfg.Concurrency,
	}, t), t}, nil
}

// httpClient returns c, or when c is nil a client whose response headers
// must arrive within responseHeaderTimeout.
func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t = t.Clone()
		t.ResponseHeaderTimeout = responseHeaderTimeout
		return &http.Client{Transport: t}
	}
	return &http.Client{Transport: http.DefaultTransport}
}

// transport sends chat.Requests to a Chat Completions endpoint.
type transport struct {
	cfg    Config
	url    string
	client chat.Client
	// noSchema is set once the endpoint refused response_format: requests
	// then carry the schema in the prompt only.
	noSchema atomic.Bool
}

// request is the Chat Completions request body.
type request struct {
	Model          string          `json:"model"`
	Messages       []chat.Message  `json:"messages"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	// MaxCompletionTokens is the response cap, reasoning included.
	MaxCompletionTokens int64  `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string `json:"reasoning_effort,omitempty"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

// response is the Chat Completions response body. An OpenAI-compatible
// endpoint may answer 200 with an error and no choices.
type response struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"message"`
		FinishReason string    `json:"finish_reason"`
		Error        *apiError `json:"error"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int64 `json:"prompt_tokens"`
		CompletionTokens    int64 `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *apiError `json:"error"`
}

// apiError is the error object of the API. Its code is a string for
// OpenAI; some compatible endpoints give a number.
type apiError struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

// code returns the error code as text, unquoted.
func (e *apiError) code() string {
	var s string
	if json.Unmarshal(e.Code, &s) == nil {
		return s
	}
	return string(e.Code)
}

// Send performs one Chat Completions request. When the endpoint refuses
// response_format, it sends the request again without it, once, and leaves
// it out of later requests.
func (t *transport) Send(ctx context.Context, req chat.Request) (*chat.Reply, error) {
	body := request{
		Model:               t.cfg.Model,
		Messages:            req.Messages,
		MaxCompletionTokens: t.cfg.MaxTokens,
		ReasoningEffort:     t.cfg.Effort,
	}
	if !t.noSchema.Load() {
		body.ResponseFormat = &responseFormat{Type: "json_schema", JSONSchema: jsonSchema{
			Name: req.SchemaName, Strict: true, Schema: req.Schema,
		}}
	}
	raw, err := t.client.PostJSON(ctx, t.url, body)
	if err != nil && body.ResponseFormat != nil && schemaRefused(err) {
		t.noSchema.Store(true)
		body.ResponseFormat = nil
		raw, err = t.client.PostJSON(ctx, t.url, body)
	}
	if err != nil {
		return nil, classify(err)
	}
	var resp response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("%s: %w: response is not JSON: %w", name, ErrMalformed, err)
	}
	if resp.Error != nil && len(resp.Choices) == 0 {
		return nil, apiFailure(resp.Error)
	}

	reply := &chat.Reply{}
	if u := resp.Usage; u != nil {
		var cached int64
		if u.PromptTokensDetails != nil {
			cached = u.PromptTokensDetails.CachedTokens
		}
		// prompt_tokens includes the cached ones; InputTokens does not, as
		// for claude.
		reply.Usage = ruleeval.Usage{
			InputTokens:     u.PromptTokens - cached,
			CacheReadTokens: cached,
			OutputTokens:    u.CompletionTokens,
		}
	}
	if len(resp.Choices) == 0 {
		return reply, fmt.Errorf("%s: %w: no choices in the response", name, ErrMalformed)
	}
	c := resp.Choices[0]
	switch {
	case c.Error != nil:
		return reply, apiFailure(c.Error)
	case c.Message.Refusal != nil && *c.Message.Refusal != "":
		return reply, fmt.Errorf("%s: %w: %s", name, ErrRefused, *c.Message.Refusal)
	case c.FinishReason == "length":
		return reply, fmt.Errorf("%s: %w (max tokens %d)", name, ErrTruncated, t.cfg.MaxTokens)
	case c.FinishReason == "content_filter":
		return reply, fmt.Errorf("%s: %w: content filter", name, ErrRefused)
	case c.Message.Content == nil || *c.Message.Content == "":
		return reply, fmt.Errorf("%s: %w: empty content (finish_reason %q)", name, ErrMalformed, c.FinishReason)
	}
	reply.Text = *c.Message.Content
	return reply, nil
}

// unavailable reports whether status means that no request will succeed:
// bad credentials, no access or an unknown model.
func unavailable(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return true
	}
	return false
}

// errorOf decodes the error object of a failed response's body, or nil.
func errorOf(body []byte) *apiError {
	var b struct {
		Error *apiError `json:"error"`
	}
	if json.Unmarshal(body, &b) != nil {
		return nil
	}
	return b.Error
}

// quotaExhausted reports whether a failed response is a 429 for an
// exhausted quota or billing limit rather than a rate limit: no retry
// passes until the account is topped up.
func quotaExhausted(se *chat.StatusError) bool {
	if se.Status != http.StatusTooManyRequests {
		return false
	}
	e := errorOf(se.Body)
	if e == nil {
		return false
	}
	switch {
	case e.code() == "insufficient_quota", e.Type == "insufficient_quota", e.code() == "billing_hard_limit_reached":
		return true
	}
	return false
}

// schemaRefused reports whether err is a 400 refusing response_format as
// unsupported, as an OpenAI-compatible endpoint without structured outputs
// answers. A schema the endpoint finds invalid is not refused that way: the
// fault is the schema's, and dropping it would silently stop enforcing it.
func schemaRefused(err error) bool {
	var se *chat.StatusError
	if !errors.As(err, &se) || se.Status != http.StatusBadRequest {
		return false
	}
	e := errorOf(se.Body)
	if e == nil {
		return false
	}
	msg := strings.ToLower(e.Message)
	if strings.Contains(msg, "invalid schema") {
		return false
	}
	named := e.Param == "response_format" || strings.Contains(msg, "response_format") || strings.Contains(msg, "json_schema")
	unsupported := false
	for _, w := range []string{"not supported", "unsupported", "does not support", "unrecognized", "unknown parameter", "not allowed"} {
		unsupported = unsupported || strings.Contains(msg, w)
	}
	return named && unsupported
}

// apiFailure classifies an error returned with status 200, its code
// standing for a status when it is a number.
func apiFailure(e *apiError) error {
	var status int
	_, _ = fmt.Sscan(e.code(), &status)
	if unavailable(status) {
		return fmt.Errorf("%w: %s: error %s: %s", ruleeval.ErrUnavailable, name, e.code(), e.Message)
	}
	return fmt.Errorf("%s: error %s: %s", name, e.code(), e.Message)
}

// responseError is a failed response worded by its error object's message.
// It unwraps to the response.
type responseError struct {
	se   *chat.StatusError
	text string
}

func (e *responseError) Error() string { return e.text }
func (e *responseError) Unwrap() error { return e.se }

// classify maps a failed request: credential, permission, model and quota
// errors become ruleeval.ErrUnavailable and a context overflow
// ErrContextExceeded; anything else, retries spent, is returned with
// context.
func classify(err error) error {
	var se *chat.StatusError
	if !errors.As(err, &se) {
		return fmt.Errorf("%s: request failed: %w", name, err)
	}
	msg, code := string(se.Body), ""
	if e := errorOf(se.Body); e != nil {
		msg, code = e.Message, e.code()
	}
	switch {
	case unavailable(se.Status), quotaExhausted(se), se.Status == http.StatusBadRequest && code == "invalid_api_key":
		return fmt.Errorf("%w: %s: %w", ruleeval.ErrUnavailable, name, &responseError{se, fmt.Sprintf("HTTP %d: %s", se.Status, msg)})
	case se.Status == http.StatusBadRequest && (code == "context_length_exceeded" || strings.Contains(strings.ToLower(msg), "context length")):
		return fmt.Errorf("%s: %w: %w", name, ErrContextExceeded, &responseError{se, msg})
	}
	return fmt.Errorf("%s: %w", name, err)
}
