// Package providers constructs ruleeval.Provider implementations by name.
// It exists so that ruleeval itself never imports a concrete provider
// (which would create an import cycle through ruleeval/prompt).
package providers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/claude"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/ollama"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openai"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openrouter"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/triage"
)

// Sentinel errors returned by New; test with errors.Is.
var (
	// ErrStatic signals that the configuration asks for no AI provider at
	// all; the caller should run the evaluator in static-only mode.
	ErrStatic = errors.New("providers: static-only evaluation requested")
	// ErrProviderNotImplemented signalled a provider name that was
	// recognised but not shipped yet.
	//
	// Deprecated: New no longer returns it; every recognised provider is
	// implemented.
	ErrProviderNotImplemented = errors.New("providers: provider not implemented")
	// ErrUnknownProvider signals a provider name that is not recognised.
	ErrUnknownProvider = errors.New("providers: unknown provider")
)

// Options carries the evaluator settings from .strspc/config.yaml.
type Options struct {
	// APIKey defaults to the provider's environment variable; ollama takes
	// none.
	APIKey string
	// Model takes the provider default when empty. openrouter and ollama
	// have none and require it.
	Model string
	// Endpoint is a custom base URL; empty for the provider default (for
	// ollama, http://localhost:11434).
	Endpoint string
	// Effort takes the provider default when empty.
	Effort string
	// Concurrency takes the provider default when zero.
	Concurrency int
	// MaxRulesPerRequest caps the rules sharing one request; zero takes the
	// provider default. The provider reports the effective cap through
	// ruleeval.RuleGrouper.
	MaxRulesPerRequest int

	// Triage, from evaluator.triage, puts a cheap evaluator in front of the
	// provider; nil for none.
	Triage *TriageOptions

	// HTTPClient overrides the transport (tests).
	HTTPClient *http.Client
}

// TriageOptions carries evaluator.triage from .strspc/config.yaml.
type TriageOptions struct {
	// Provider names the triage evaluator. Only "jev" is known.
	Provider string
	// Model takes the triage provider's default when empty.
	Model string
	// Threshold is the probability of violation under which a rule is
	// cleared, in [0, 1); triage.DefaultThreshold when nil. Core's schema
	// allows 1, which is refused: it would clear almost every rule.
	Threshold *float64
	// APIKey defaults to the triage provider's environment variables.
	APIKey string
}

// New returns a Provider for name. Names are matched case-insensitively.
//
//	"" (a null provider), "static-only" → ErrStatic (SPCFG-014)
//	"claude"                            → claude.New
//	"openai"                            → openai.New (experimental)
//	"openrouter"                        → openrouter.New (experimental)
//	"ollama"                            → ollama.New (experimental)
//	anything else                       → ErrUnknownProvider
//
// openrouter takes its key from o.APIKey or OPENROUTER_API_KEY; ollama
// takes none and calls o.Endpoint, or a local server by default. Neither
// has a default model: without o.Model, New fails.
//
// The strings "static" and "null" are unknown: only a null provider and
// static-only mean no evaluator (SPCFG-014), and the error says so.
//
// With o.Triage set, the provider is wrapped by triage.New with the triage
// evaluator in front:
//
//	"jev"         → jev.New
//	anything else → ErrUnknownProvider
//
// The triage name is checked before either provider is built, so an unknown
// one is reported ahead of a missing key. Triage with a static-only name is
// an error, not ErrStatic, so that the configuration is not run without it
// unnoticed.
func New(name string, o Options) (ruleeval.Provider, error) {
	if o.Triage != nil && triageName(o.Triage.Provider) != "jev" {
		return nil, fmt.Errorf("%w: triage %q", ErrUnknownProvider, o.Triage.Provider)
	}
	p, err := newProvider(name, o)
	if err != nil {
		if o.Triage != nil && errors.Is(err, ErrStatic) {
			return nil, fmt.Errorf("providers: evaluator.triage needs an AI provider, not %q", name)
		}
		return nil, err
	}
	if o.Triage == nil {
		return p, nil
	}
	return withTriage(p, *o.Triage, o.HTTPClient)
}

// HasEvaluator reports whether a configuration whose evaluator.provider is
// provider has an evaluator (SPCFG-014): one whose provider is neither null
// nor static-only. A null provider reaches Go as the empty string; a string
// of spaces is not null. Any other name has an evaluator, even one New does
// not know, which New then refuses.
func HasEvaluator(provider string) bool {
	return provider != "" && !strings.EqualFold(strings.TrimSpace(provider), "static-only")
}

func newProvider(name string, o Options) (ruleeval.Provider, error) {
	if !HasEvaluator(name) {
		return nil, ErrStatic
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "static", "null":
		return nil, fmt.Errorf("%w: %q: for no evaluator, write static-only or leave provider null (SPCFG-014)", ErrUnknownProvider, name)
	case "claude":
		return claude.New(claude.Config{
			APIKey:             o.APIKey,
			Model:              o.Model,
			BaseURL:            o.Endpoint,
			Effort:             o.Effort,
			Concurrency:        o.Concurrency,
			MaxRulesPerRequest: o.MaxRulesPerRequest,
			HTTPClient:         o.HTTPClient,
		})
	case "openai":
		return openai.New(openai.Config{
			APIKey:             o.APIKey,
			Model:              o.Model,
			BaseURL:            o.Endpoint,
			Effort:             o.Effort,
			Concurrency:        o.Concurrency,
			MaxRulesPerRequest: o.MaxRulesPerRequest,
			HTTPClient:         o.HTTPClient,
		})
	case "openrouter":
		return openrouter.New(openrouter.Config{
			APIKey:             o.APIKey,
			Model:              o.Model,
			BaseURL:            o.Endpoint,
			Effort:             o.Effort,
			Concurrency:        o.Concurrency,
			MaxRulesPerRequest: o.MaxRulesPerRequest,
			HTTPClient:         o.HTTPClient,
		})
	case "ollama":
		return ollama.New(ollama.Config{
			Model:              o.Model,
			Endpoint:           o.Endpoint,
			Effort:             o.Effort,
			Concurrency:        o.Concurrency,
			MaxRulesPerRequest: o.MaxRulesPerRequest,
			HTTPClient:         o.HTTPClient,
		})
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownProvider, name)
	}
}

// withTriage puts the triage evaluator that t names in front of full.
func withTriage(full ruleeval.Provider, t TriageOptions, hc *http.Client) (ruleeval.Provider, error) {
	f, ok := full.(triage.Full)
	if !ok {
		return nil, fmt.Errorf("providers: %T cannot be triaged: it lacks batching or a model description", full)
	}
	// New has checked the name: "jev" is the only triage evaluator.
	fast, err := jev.New(jev.Config{APIKey: t.APIKey, Model: t.Model, HTTPClient: hc})
	if err != nil {
		return nil, err
	}
	p, err := triage.New(fast, f, triage.Config{Threshold: t.Threshold})
	if err != nil {
		return nil, err // not a typed nil in the interface
	}
	return p, nil
}

func triageName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
