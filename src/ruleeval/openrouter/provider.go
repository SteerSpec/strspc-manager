// Package openrouter implements ruleeval.Provider and ruleeval.BatchProvider
// on top of OpenRouter (https://openrouter.ai), which gives one API key the
// choice of many vendors' models through an OpenAI-compatible Chat
// Completions API. It is experimental: no live test runs in CI yet.
//
// The evaluation follows the claude provider's contract (see package
// ruleeval/internal/chat): verdicts keyed by rule id, then one detail
// request per violated rule that confirms or withdraws it. Every request
// sends its JSON Schema as a strict response_format and quotes it in a
// strict JSON instruction; a reply that is not the JSON asked for is asked
// again once.
//
// Requests are routed only to backends that honour every parameter
// (provider.require_parameters), so that the schema is enforced, and, unless
// Config.AllowDataCollection is set, only to backends that do not store
// prompts (provider.data_collection "deny"): diffs are source code. A model
// that no such backend serves fails with ruleeval.ErrUnavailable. The cost
// OpenRouter reports is added to ruleeval.Usage.Cost.
//
// Requests are retried on network errors, 408, 409, 429 and 5xx, honouring
// Retry-After. Bad credentials (401), missing credits (402), an unknown
// model or route (404) and a 403 that refuses the key or the account are
// reported as ruleeval.ErrUnavailable. A 403 that flags the input, by
// moderation or a guardrail's content check, is rejected with ErrFlagged,
// and so is a 403 of a kind not recognised, without ErrFlagged: the rules
// of that verdict request get no verdict and an error in
// BatchResponse.Errors, while the batch's other requests go on
// (chat.ErrRequestRejected). A flagged detail request leaves its verdict
// standing without an explanation. In an audit too large for one request,
// it fails the batch.
package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/SteerSpec/strspc-manager/src/internal/httpsonly"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/chat"
)

// Defaults applied when the corresponding Config field is zero.
const (
	// DefaultBaseURL is the OpenRouter API.
	DefaultBaseURL = "https://openrouter.ai/api/v1"
	// EnvAPIKey is the environment variable consulted for the OpenRouter
	// key when Config.APIKey is empty.
	EnvAPIKey = "OPENROUTER_API_KEY"
	// Title is the application name sent to OpenRouter for attribution
	// (X-Title).
	Title = "strspc"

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
	// ErrFlagged is returned for a request whose input OpenRouter refused
	// with a 403, by moderation or a guardrail's content check. It fails
	// the rules of that request only (chat.ErrRequestRejected).
	ErrFlagged = errors.New("input flagged by OpenRouter")
)

// validEfforts are the reasoning efforts accepted, those of the claude
// provider, all of which OpenRouter's reasoning.effort takes. Whether a
// model's backends take reasoning is not checked here: with
// require_parameters, a model none of whose backends does may have no
// route, and fails as unavailable.
var validEfforts = map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// Config configures the provider. Zero fields take the defaults.
type Config struct {
	// APIKey defaults to $OPENROUTER_API_KEY.
	APIKey string
	// Model is the model to call, in OpenRouter's vendor/model form, such
	// as anthropic/claude-sonnet-4.6. Required: there is no default.
	Model string
	// BaseURL is the API root the path /chat/completions is appended to;
	// empty for DefaultBaseURL. It must be https, or http to a loopback
	// host.
	BaseURL string
	// Effort is the reasoning effort, one of low | medium | high | xhigh |
	// max, sent as reasoning.effort; empty leaves it to the model and sends
	// none.
	Effort string
	// AllowDataCollection lets OpenRouter route requests to backends that
	// may store prompts or train on them (provider.data_collection
	// "allow"). Off by default. providers.New never sets it: no config key
	// asks for it, and diffs are source code.
	AllowDataCollection bool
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

// Provider evaluates rules with a model reached through OpenRouter. It is
// safe for concurrent use.
type Provider struct {
	*chat.Provider
}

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
const name = "openrouter"

// New creates a Provider. It fails with ruleeval.ErrUnavailable when no
// API key is configured, and with a plain error for a missing model, a model
// not in vendor/model form, an invalid effort or an invalid endpoint.
func New(cfg Config) (*Provider, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv(EnvAPIKey)
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("%w: no API key (set %s or evaluator.api_key)", ruleeval.ErrUnavailable, EnvAPIKey)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%s: no model: set evaluator.model to an OpenRouter model id, such as anthropic/claude-sonnet-4.6", name)
	}
	if vendor, model, ok := strings.Cut(cfg.Model, "/"); !ok || strings.TrimSpace(vendor) == "" || strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("%s: model %q is not in vendor/model form, such as anthropic/claude-sonnet-4.6", name, cfg.Model)
	}
	if cfg.Effort != "" && !validEfforts[cfg.Effort] {
		return nil, fmt.Errorf("%s: invalid effort %q (want low, medium, high, xhigh or max)", name, cfg.Effort)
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
	header.Set("X-Title", Title)
	t := &transport{
		cfg: cfg,
		url: strings.TrimSuffix(cfg.BaseURL, "/") + "/chat/completions",
		client: chat.Client{
			HTTP:       httpsonly.Client(httpClient(cfg.HTTPClient), 0),
			Header:     header,
			MaxRetries: cfg.MaxRetries,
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
	}, t)}, nil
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

// transport sends chat.Requests to OpenRouter's Chat Completions endpoint.
type transport struct {
	cfg    Config
	url    string
	client chat.Client
}

// request is the Chat Completions request body, with OpenRouter's
// parameters.
type request struct {
	Model          string         `json:"model"`
	Messages       []chat.Message `json:"messages"`
	ResponseFormat responseFormat `json:"response_format"`
	// MaxTokens is the response cap, reasoning included.
	MaxTokens int64      `json:"max_tokens"`
	Reasoning *reasoning `json:"reasoning,omitempty"`
	Provider  routing    `json:"provider"`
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

// reasoning is OpenRouter's reasoning setting.
type reasoning struct {
	Effort string `json:"effort"`
}

// routing is OpenRouter's provider routing preferences.
type routing struct {
	RequireParameters bool   `json:"require_parameters"`
	DataCollection    string `json:"data_collection"`
}

// response is the Chat Completions response body. OpenRouter answers 200
// with an error and no choices for a failure after the backend accepted
// the request, and may set an error on a choice.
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
		Cost float64 `json:"cost"`
	} `json:"usage"`
	Error *apiError `json:"error"`
}

// apiError is OpenRouter's error object: code is the HTTP status, and
// metadata says more for some, such as the reasons a moderation flagged the
// input.
type apiError struct {
	Code     json.RawMessage `json:"code"`
	Message  string          `json:"message"`
	Metadata map[string]any  `json:"metadata"`
}

// status returns the error code as an HTTP status, or 0 when it is not a
// number.
func (e *apiError) status() int {
	var n int
	if json.Unmarshal(e.Code, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(e.Code, &s) == nil {
		_, _ = fmt.Sscan(s, &n)
	}
	return n
}

// Send performs one Chat Completions request.
func (t *transport) Send(ctx context.Context, req chat.Request) (*chat.Reply, error) {
	body := request{
		Model:    t.cfg.Model,
		Messages: req.Messages,
		ResponseFormat: responseFormat{Type: "json_schema", JSONSchema: jsonSchema{
			Name: req.SchemaName, Strict: true, Schema: req.Schema,
		}},
		MaxTokens: t.cfg.MaxTokens,
		Provider:  routing{RequireParameters: true, DataCollection: "deny"},
	}
	if t.cfg.AllowDataCollection {
		body.Provider.DataCollection = "allow"
	}
	if t.cfg.Effort != "" {
		body.Reasoning = &reasoning{Effort: t.cfg.Effort}
	}
	raw, err := t.client.PostJSON(ctx, t.url, body)
	if err != nil {
		return nil, classify(err)
	}
	var resp response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("%s: %w: response is not JSON: %w", name, ErrMalformed, err)
	}
	if resp.Error != nil && len(resp.Choices) == 0 {
		return nil, failure(resp.Error.status(), resp.Error, nil)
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
			Cost:            u.Cost,
		}
	}
	if len(resp.Choices) == 0 {
		return reply, fmt.Errorf("%s: %w: no choices in the response", name, ErrMalformed)
	}
	c := resp.Choices[0]
	switch {
	case c.Error != nil:
		return reply, failure(c.Error.status(), c.Error, nil)
	case c.Message.Refusal != nil && *c.Message.Refusal != "":
		return reply, fmt.Errorf("%s: %w: %s", name, ErrRefused, *c.Message.Refusal)
	case c.FinishReason == "length":
		return reply, fmt.Errorf("%s: %w (max tokens %d)", name, ErrTruncated, t.cfg.MaxTokens)
	case c.FinishReason == "content_filter":
		return reply, fmt.Errorf("%s: %w: content filter", name, ErrRefused)
	case c.FinishReason == "error":
		return reply, fmt.Errorf("%s: the model failed to complete the reply (finish_reason error)", name)
	case c.Message.Content == nil || *c.Message.Content == "":
		return reply, fmt.Errorf("%s: %w: empty content (finish_reason %q)", name, ErrMalformed, c.FinishReason)
	}
	reply.Text = *c.Message.Content
	return reply, nil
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

// A 403 from OpenRouter is one of three kinds. OpenRouter's errors
// reference (https://openrouter.ai/docs/api-reference/errors) lists 403 for
// "insufficient permissions, guardrail block, or moderation flag" and gives
// the metadata of a moderation flag (reasons, flagged_input); its guardrails
// guide gives a content block such as a prompt-injection match ("Request
// blocked: …", metadata.patterns), and policy blocks (budget, model or
// provider allowlist, data region) that refuse every request alike.
type forbidden int

const (
	// forbiddenUnknown is a 403 of neither recognised kind: it fails its
	// own request, so that an input flag worded in a new way does not stop
	// every rule.
	forbiddenUnknown forbidden = iota
	// forbiddenInput flags the input of this request alone.
	forbiddenInput
	// forbiddenAccount refuses the key or the account: every request
	// would fail the same way.
	forbiddenAccount
)

// kindOf tells what a 403's error object refuses. The input markers are
// checked first: a moderation message may also name the key's settings.
// Mistaking an account refusal for an input flag costs failed requests;
// the other way round, it stops every rule on one input, so the account
// markers are kept narrow.
func kindOf(e *apiError) forbidden {
	if e == nil {
		return forbiddenUnknown
	}
	for _, k := range []string{"reasons", "flagged_input", "patterns"} {
		if _, ok := e.Metadata[k]; ok {
			return forbiddenInput
		}
	}
	msg := strings.ToLower(e.Message)
	for _, w := range []string{"flagged", "moderation", "injection", "sensitive", "content filter", "request blocked"} {
		if strings.Contains(msg, w) {
			return forbiddenInput
		}
	}
	// Whole phrases only: a content check may quote words such as "key".
	for _, w := range []string{"api key", "permission", "unauthorized", "budget", "credits", "allowlist", "data region"} {
		if strings.Contains(msg, w) {
			return forbiddenAccount
		}
	}
	return forbiddenUnknown
}

// responseError is a failed response worded by its error object's message.
// It unwraps to the response.
type responseError struct {
	se   *chat.StatusError
	text string
}

func (e *responseError) Error() string { return e.text }
func (e *responseError) Unwrap() error { return e.se }

// failure classifies an error of status, from a failed response (se set)
// or from the error object of a 200 response (se nil): bad credentials, no
// credits, an unknown model or route and a 403 that refuses the account
// become ruleeval.ErrUnavailable; a 403 that flags the input ErrFlagged; a
// context overflow ErrContextExceeded. A 403 of unknown kind is rejected
// as a flagged one is, without ErrFlagged. Any other error fails the batch,
// but not the evaluation of other entities.
func failure(status int, e *apiError, se *chat.StatusError) error {
	msg := ""
	if e != nil {
		msg = e.Message
	} else if se != nil {
		msg = string(se.Body)
	}
	// An error in a 200 response gives its status as its code only.
	cause := fmt.Errorf("error %d: %s", status, msg)
	if se != nil {
		cause = &responseError{se, fmt.Sprintf("HTTP %d: %s", status, msg)}
	}
	switch {
	case status == http.StatusForbidden && kindOf(e) == forbiddenInput:
		return chat.Rejected(fmt.Errorf("%s: %w: %w", name, ErrFlagged, cause))
	case status == http.StatusUnauthorized, status == http.StatusPaymentRequired, status == http.StatusNotFound,
		status == http.StatusForbidden && kindOf(e) == forbiddenAccount:
		return fmt.Errorf("%w: %s: %w", ruleeval.ErrUnavailable, name, cause)
	case status == http.StatusForbidden:
		// Of a kind not recognised: taken as about this input, not the
		// account, so it does not stop every rule.
		return chat.Rejected(fmt.Errorf("%s: %w", name, cause))
	case status == http.StatusBadRequest && strings.Contains(strings.ToLower(msg), "context length"):
		return fmt.Errorf("%s: %w: %w", name, ErrContextExceeded, cause)
	}
	return fmt.Errorf("%s: %w", name, cause)
}

// classify maps a failed request; a network error, retries spent, is
// returned with context.
func classify(err error) error {
	var se *chat.StatusError
	if !errors.As(err, &se) {
		return fmt.Errorf("%s: request failed: %w", name, err)
	}
	return failure(se.Status, errorOf(se.Body), se)
}
