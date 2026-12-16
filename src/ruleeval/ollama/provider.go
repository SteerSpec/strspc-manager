// Package ollama implements ruleeval.Provider and ruleeval.BatchProvider on
// top of the Ollama HTTP API (POST /api/chat), for models served by a local
// Ollama server. It takes no API key. It is experimental: no live test runs
// in CI yet.
//
// The evaluation follows the claude provider's contract (see package
// ruleeval/internal/chat): verdicts keyed by rule id, then one detail
// request per violated rule that confirms or withdraws it. Every request
// passes its JSON Schema as Ollama's format, which constrains the output,
// and quotes it in a strict JSON instruction; a reply that is not the JSON
// asked for is asked again once.
//
// Ollama fits a prompt longer than the context window by cutting it, without
// an error. So before its first request the provider reads the model's
// context length from /api/show and refuses a model whose window is smaller
// than the input budget plus the output cap, or that does not report one;
// every request then sets num_ctx to that sum, which the planner keeps each
// request within. A reply whose prompt and output filled the window anyway,
// as an estimate that fell short would, fails with ErrContextExceeded rather
// than be trusted.
//
// /api/show also says whether the model thinks. A thinking model is sent
// think false, unless Config.Effort is set, which turns thinking on; an
// effort for a model that does not think is refused.
//
// Requests are retried on network errors, 408, 409, 429 and 5xx, honouring
// Retry-After. A server that refuses the connection, or a model it does not
// have (404), is reported as ruleeval.ErrUnavailable.
package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SteerSpec/strspc-manager/src/internal/httpsonly"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/chat"
)

// Defaults applied when the corresponding Config field is zero.
const (
	// DefaultEndpoint is the address of a local Ollama server.
	DefaultEndpoint = "http://localhost:11434"

	// DefaultMaxTokens caps the response size, thinking included
	// (num_predict), when Config.MaxTokens is zero.
	DefaultMaxTokens = 8192
	// DefaultMaxInputTokens is the per-request input budget, which drives
	// diff chunking, when Config.MaxInputTokens is zero. With
	// DefaultMaxTokens it makes a 32,768-token context window, which a
	// local machine can hold.
	DefaultMaxInputTokens = 24576
	// DefaultMaxRulesPerRequest bounds how many rules share one request
	// when Config.MaxRulesPerRequest is zero.
	DefaultMaxRulesPerRequest = 20
	// DefaultConcurrency is the number of concurrent requests within one
	// batch when Config.Concurrency is zero: one, as a local server runs
	// one request of a model at a time unless told otherwise.
	DefaultConcurrency = 1
	// DefaultMaxRetries is the number of retries when Config.MaxRetries is
	// zero.
	DefaultMaxRetries = 2

	// responseHeaderTimeout bounds the wait for a response's headers, which
	// Ollama sends only once the model has answered.
	responseHeaderTimeout = 30 * time.Minute
)

// Sentinel errors, shared with the other chat providers; test with
// errors.Is.
var (
	// ErrTruncated is returned when the reply hit MaxTokens.
	ErrTruncated = chat.ErrTruncated
	// ErrMalformed is returned when a reply, asked again once, is still not
	// the JSON asked for.
	ErrMalformed = chat.ErrMalformed
	// ErrContextExceeded is returned when a request filled the context
	// window, so that Ollama may have cut its prompt.
	ErrContextExceeded = chat.ErrContextExceeded
)

// validEfforts are the efforts accepted, those of the claude provider. Any
// of them turns thinking on: Ollama's thinking levels are model-defined, so
// the level itself is not sent.
var validEfforts = map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// Config configures the provider. Zero fields take the defaults.
type Config struct {
	// Model is the model to call, as `ollama list` names it. Required:
	// there is no default.
	Model string
	// Endpoint is the server's base URL; empty for DefaultEndpoint. It must
	// be https, or http to a loopback host.
	Endpoint string
	// Effort, one of low | medium | high | xhigh | max, turns a thinking
	// model's thinking on; empty turns it off.
	Effort string
	// MaxTokens is the response token cap, thinking included (num_predict).
	MaxTokens int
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

// Provider evaluates rules with a model served by Ollama. It is safe for
// concurrent use.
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
const name = "ollama"

// New creates a Provider. It fails with a plain error for a missing model,
// an invalid effort or an invalid endpoint. It sends no request: a server
// that cannot be reached is found out by the first evaluation.
func New(cfg Config) (*Provider, error) {
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%s: no model: set evaluator.model to a model the server has, as `ollama list` names it", name)
	}
	if cfg.Effort != "" && !validEfforts[cfg.Effort] {
		return nil, fmt.Errorf("%s: invalid effort %q (want low, medium, high, xhigh or max)", name, cfg.Effort)
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = DefaultEndpoint
	}
	if err := httpsonly.Validate(cfg.Endpoint); err != nil {
		return nil, fmt.Errorf("%s: endpoint: %w", name, err)
	}
	cfg.Endpoint = strings.TrimSuffix(cfg.Endpoint, "/")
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

	t := &transport{
		cfg:    cfg,
		numCtx: cfg.MaxInputTokens + cfg.MaxTokens,
		client: chat.Client{
			HTTP:       httpsonly.Client(httpClient(cfg.HTTPClient), 0),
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
		MaxTokens:          int64(cfg.MaxTokens),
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

// transport sends chat.Requests to /api/chat.
type transport struct {
	cfg Config
	// numCtx is the context window every request asks for.
	numCtx int
	client chat.Client

	mu sync.Mutex
	// model is what /api/show said of the model; nil until it answered.
	model *modelInfo
}

// modelInfo is what the provider needs of /api/show.
type modelInfo struct {
	// contextLength is the model's context window.
	contextLength int
	// thinks is whether the model has the thinking capability.
	thinks bool
}

// showResponse is the part of the /api/show response read.
type showResponse struct {
	ModelInfo    map[string]any `json:"model_info"`
	Capabilities []string       `json:"capabilities"`
}

// info returns what /api/show says of the model, asking once: a failed
// call is made again by the next request. A model whose context window is
// smaller than numCtx, or not reported, is refused with
// ruleeval.ErrUnavailable: Ollama would cut its prompts.
func (t *transport) info(ctx context.Context) (*modelInfo, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.model != nil {
		return t.model, nil
	}
	raw, err := t.client.PostJSON(ctx, t.cfg.Endpoint+"/api/show", map[string]string{"model": t.cfg.Model})
	if err != nil {
		return nil, t.classify(err)
	}
	var show showResponse
	if err := json.Unmarshal(raw, &show); err != nil {
		return nil, fmt.Errorf("%s: /api/show: response is not JSON: %w", name, err)
	}
	m := &modelInfo{thinks: slices.Contains(show.Capabilities, "thinking")}
	if arch, ok := show.ModelInfo["general.architecture"].(string); ok {
		if n, ok := show.ModelInfo[arch+".context_length"].(float64); ok {
			m.contextLength = int(n)
		}
	}
	if m.contextLength <= 0 {
		return nil, fmt.Errorf("%w: %s: model %s does not report its context window in /api/show, so a prompt cut to fit it would go unnoticed: use a model whose model_info gives <architecture>.context_length",
			ruleeval.ErrUnavailable, name, t.cfg.Model)
	}
	if m.contextLength < t.numCtx {
		return nil, fmt.Errorf("%w: %s: model %s has a context window of %d tokens, less than the %d a request needs (input budget %d, output cap %d): Ollama would cut the prompts; use a model with a larger window",
			ruleeval.ErrUnavailable, name, t.cfg.Model, m.contextLength, t.numCtx, t.cfg.MaxInputTokens, t.cfg.MaxTokens)
	}
	if t.cfg.Effort != "" && !m.thinks {
		return nil, fmt.Errorf("%w: %s: model %s does not think, so effort %q has no use: leave evaluator.effort unset",
			ruleeval.ErrUnavailable, name, t.cfg.Model, t.cfg.Effort)
	}
	t.model = m
	return m, nil
}

// request is the /api/chat request body.
type request struct {
	Model    string         `json:"model"`
	Messages []chat.Message `json:"messages"`
	Stream   bool           `json:"stream"`
	Format   map[string]any `json:"format"`
	// Think is sent to a thinking model only: another refuses it.
	Think   *bool   `json:"think,omitempty"`
	Options options `json:"options"`
}

// options are the model options of a request. Temperature 0 makes the
// verdicts as repeatable as the model allows.
type options struct {
	NumCtx      int     `json:"num_ctx"`
	NumPredict  int     `json:"num_predict"`
	Temperature float64 `json:"temperature"`
}

// response is the non-streamed /api/chat response body.
type response struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Done            bool   `json:"done"`
	DoneReason      string `json:"done_reason"`
	PromptEvalCount int64  `json:"prompt_eval_count"`
	EvalCount       int64  `json:"eval_count"`
	Error           string `json:"error"`
}

// Send performs one /api/chat request.
func (t *transport) Send(ctx context.Context, req chat.Request) (*chat.Reply, error) {
	m, err := t.info(ctx)
	if err != nil {
		return nil, err
	}
	body := request{
		Model:    t.cfg.Model,
		Messages: req.Messages,
		Format:   req.Schema,
		Options:  options{NumCtx: t.numCtx, NumPredict: t.cfg.MaxTokens},
	}
	if m.thinks {
		think := t.cfg.Effort != ""
		body.Think = &think
	}
	raw, err := t.client.PostJSON(ctx, t.cfg.Endpoint+"/api/chat", body)
	if err != nil {
		return nil, t.classify(err)
	}
	var resp response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("%s: %w: response is not JSON: %w", name, ErrMalformed, err)
	}
	if resp.Error != "" {
		return nil, fmt.Errorf("%s: %s", name, resp.Error)
	}
	reply := &chat.Reply{Usage: ruleeval.Usage{InputTokens: resp.PromptEvalCount, OutputTokens: resp.EvalCount}}
	// A filled window comes first: the prompt may have been cut, not only
	// the reply, whatever done_reason says.
	switch {
	case resp.PromptEvalCount+resp.EvalCount >= int64(t.numCtx):
		return reply, fmt.Errorf("%s: %w: the prompt (%d tokens) and the reply (%d) filled the %d-token window, so the prompt may have been cut",
			name, ErrContextExceeded, resp.PromptEvalCount, resp.EvalCount, t.numCtx)
	case resp.DoneReason == "length":
		return reply, fmt.Errorf("%s: %w (num_predict %d)", name, ErrTruncated, t.cfg.MaxTokens)
	case !resp.Done:
		return reply, fmt.Errorf("%s: %w: the response is incomplete (done false)", name, ErrMalformed)
	case resp.Message.Content == "":
		return reply, fmt.Errorf("%s: %w: empty content (done_reason %q)", name, ErrMalformed, resp.DoneReason)
	}
	reply.Text = resp.Message.Content
	return reply, nil
}

// refused reports whether err is a failure to connect: nothing listens at
// the endpoint, or its host cannot be found.
func refused(err error) bool {
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// classify maps a failed request: a server that cannot be connected to and
// a model it does not have become ruleeval.ErrUnavailable, as no request
// would succeed; anything else, retries spent, is returned with context.
func (t *transport) classify(err error) error {
	var se *chat.StatusError
	if !errors.As(err, &se) {
		if refused(err) {
			return fmt.Errorf("%w: %s: no server at %s (is Ollama running? set evaluator.endpoint for another address): %w",
				ruleeval.ErrUnavailable, name, t.cfg.Endpoint, err)
		}
		return fmt.Errorf("%s: request to %s failed: %w", name, t.cfg.Endpoint, err)
	}
	msg := string(se.Body)
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(se.Body, &body) == nil && body.Error != "" {
		msg = body.Error
	}
	cause := &responseError{se, fmt.Sprintf("HTTP %d: %s", se.Status, msg)}
	if se.Status == http.StatusNotFound {
		return fmt.Errorf("%w: %s: %w (pull the model with `ollama pull %s`, or set evaluator.endpoint to the server that has it)",
			ruleeval.ErrUnavailable, name, cause, t.cfg.Model)
	}
	return fmt.Errorf("%s: %w", name, cause)
}

// responseError is a failed response worded by its error message. It
// unwraps to the response.
type responseError struct {
	se   *chat.StatusError
	text string
}

func (e *responseError) Error() string { return e.text }
func (e *responseError) Unwrap() error { return e.se }
