package providers_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openai"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openrouter"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/providers"
)

// Only a null provider (empty once decoded) and static-only mean no
// evaluator (SPCFG-014).
func TestNew_Static(t *testing.T) {
	for _, name := range []string{"", "static-only", " Static-Only "} {
		p, err := providers.New(name, providers.Options{})
		if !errors.Is(err, providers.ErrStatic) || p != nil {
			t.Errorf("New(%q) = %v, %v; want ErrStatic", name, p, err)
		}
	}
}

// The former aliases static and the string null are unknown providers, and
// the error says what to write instead.
func TestNew_RetiredStaticNames(t *testing.T) {
	for _, name := range []string{"static", "Static", "null", " NULL "} {
		p, err := providers.New(name, providers.Options{})
		if !errors.Is(err, providers.ErrUnknownProvider) || p != nil {
			t.Errorf("New(%q) = %v, %v; want ErrUnknownProvider", name, p, err)
			continue
		}
		if !strings.Contains(err.Error(), "static-only") || !strings.Contains(err.Error(), "SPCFG-014") {
			t.Errorf("New(%q) err = %v; want it to name static-only and SPCFG-014", name, err)
		}
	}
}

// TestHasEvaluator checks SPCFG-014: a provider that is null or static-only
// is no evaluator, and any other name is one, known to New or not.
func TestHasEvaluator(t *testing.T) {
	for name, want := range map[string]bool{
		"": false, "static-only": false, " Static-Only ": false,
		"claude": true, "openai": true, "openrouter": true, "ollama": true, "static": true, "null": true, "gemini": true, " ": true,
	} {
		if got := providers.HasEvaluator(name); got != want {
			t.Errorf("HasEvaluator(%q) = %v, want %v", name, got, want)
		}
	}
}

// openrouter is built with the evaluator settings, its key from
// OPENROUTER_API_KEY, and offers what the evaluator and the CLI
// type-assert. It has no default model.
func TestNew_OpenRouter(t *testing.T) {
	t.Setenv(openrouter.EnvAPIKey, "")
	if _, err := providers.New("openrouter", providers.Options{Model: "vendor/model"}); !errors.Is(err, ruleeval.ErrUnavailable) {
		t.Fatalf("openrouter without key = %v; want ErrUnavailable", err)
	}
	if _, err := providers.New("openrouter", providers.Options{APIKey: "k"}); err == nil || !strings.Contains(err.Error(), "evaluator.model") {
		t.Errorf("openrouter without model = %v; want an error naming evaluator.model", err)
	}

	p, err := providers.New("OpenRouter", providers.Options{
		APIKey: "k", Model: "vendor/model", Endpoint: "http://127.0.0.1:4000/api/v1", Effort: "high", MaxRulesPerRequest: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantChatProvider(t, p, "vendor/model", "high", 5)
}

// ollama is built with the evaluator settings and no key. It has no
// default model, and its endpoint must be https or a loopback http one.
func TestNew_Ollama(t *testing.T) {
	if _, err := providers.New("ollama", providers.Options{}); err == nil || !strings.Contains(err.Error(), "evaluator.model") {
		t.Errorf("ollama without model = %v; want an error naming evaluator.model", err)
	}
	if _, err := providers.New("ollama", providers.Options{Model: "m", Endpoint: "http://gpu.example:11434"}); err == nil {
		t.Error("ollama with a non-loopback http endpoint accepted")
	}
	p, err := providers.New("Ollama", providers.Options{Model: "m:7b", Endpoint: "http://127.0.0.1:11434", Effort: "high", MaxRulesPerRequest: 5})
	if err != nil {
		t.Fatal(err)
	}
	wantChatProvider(t, p, "m:7b", "high", 5)
}

// wantChatProvider checks that p, built on the chat engine, took the
// settings given and offers what the evaluator and the CLI type-assert.
func wantChatProvider(t *testing.T, p ruleeval.Provider, model, effort string, maxRules int) {
	t.Helper()
	for name, ok := range map[string]bool{
		"BatchProvider": is[ruleeval.BatchProvider](p), "Auditor": is[ruleeval.Auditor](p),
		"RuleGrouper": is[ruleeval.RuleGrouper](p), "ConflictChecker": is[ruleeval.ConflictChecker](p),
		"UsageReporter": is[ruleeval.UsageReporter](p), "Describer": is[ruleeval.Describer](p),
	} {
		if !ok {
			t.Fatalf("%T lacks %s", p, name)
		}
	}
	if d := p.(ruleeval.Describer); d.Model() != model || !strings.Contains(d.PromptVersion(), "/effort="+effort+"/") {
		t.Errorf("settings not passed: model %q, prompt version %q", d.Model(), d.PromptVersion())
	}
	if got := p.(ruleeval.RuleGrouper).MaxRulesPerRequest(); got != maxRules {
		t.Errorf("MaxRulesPerRequest = %d, want %d", got, maxRules)
	}
}

// A provider of spaces is a string, not null, so it names an unknown
// provider rather than asking for no evaluator (SPCFG-014).
func TestNew_Unknown(t *testing.T) {
	for _, name := range []string{"gemini", " ", "\t"} {
		_, err := providers.New(name, providers.Options{})
		if !errors.Is(err, providers.ErrUnknownProvider) {
			t.Errorf("New(%q) = %v; want ErrUnknownProvider", name, err)
		}
	}
}

func TestNew_Claude(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	_, err := providers.New("claude", providers.Options{})
	if !errors.Is(err, ruleeval.ErrUnavailable) {
		t.Fatalf("claude without key = %v; want ErrUnavailable", err)
	}

	p, err := providers.New("claude", providers.Options{APIKey: "test-key", Model: "claude-sonnet-5-5", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := p.(ruleeval.Describer); !ok || d.Model() != "claude-sonnet-5-5" {
		t.Errorf("claude provider should describe its model, got %T", p)
	}
	if _, ok := p.(ruleeval.BatchProvider); !ok {
		t.Error("claude provider should support batching")
	}

	if _, err := providers.New("claude", providers.Options{APIKey: "k", Effort: "ultra"}); err == nil {
		t.Error("invalid effort should be rejected")
	}
}

// The rules-per-request cap is settable and the effective one readable, so
// a caller's estimate of the requests follows the provider's.
func TestNew_ClaudeMaxRulesPerRequest(t *testing.T) {
	for set, want := range map[int]int{0: 40, 5: 5} {
		p, err := providers.New("claude", providers.Options{APIKey: "k", MaxRulesPerRequest: set})
		if err != nil {
			t.Fatal(err)
		}
		g, ok := p.(ruleeval.RuleGrouper)
		if !ok {
			t.Fatalf("claude provider should report its rules-per-request cap, got %T", p)
		}
		if got := g.MaxRulesPerRequest(); got != want {
			t.Errorf("MaxRulesPerRequest set %d = %d, want %d", set, got, want)
		}
	}
}

func TestNew_ClaudeRequiresHTTPS(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "")
	_, err := providers.New("claude", providers.Options{APIKey: "k", Endpoint: "http://llm.example"})
	if err == nil || !strings.Contains(err.Error(), "HTTPS is required") {
		t.Errorf("http endpoint: err = %v, want an HTTPS error", err)
	}
	if _, err := providers.New("claude", providers.Options{APIKey: "k", Endpoint: "http://127.0.0.1:4000"}); err != nil {
		t.Errorf("loopback http endpoint rejected: %v", err)
	}
}

// openai is built with the evaluator settings, its key from
// OPENAI_API_KEY, and offers what the evaluator and the CLI type-assert.
func TestNew_OpenAI(t *testing.T) {
	t.Setenv(openai.EnvAPIKey, "")
	if _, err := providers.New("openai", providers.Options{}); !errors.Is(err, ruleeval.ErrUnavailable) {
		t.Fatalf("openai without key = %v; want ErrUnavailable", err)
	}

	p, err := providers.New("OpenAI", providers.Options{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := p.(ruleeval.Describer); !ok || d.Model() != openai.DefaultModel {
		t.Errorf("openai provider = %T, want the default model %s", p, openai.DefaultModel)
	}
	for name, ok := range map[string]bool{
		"BatchProvider": is[ruleeval.BatchProvider](p), "Auditor": is[ruleeval.Auditor](p),
		"RuleGrouper": is[ruleeval.RuleGrouper](p), "ConflictChecker": is[ruleeval.ConflictChecker](p),
		"UsageReporter": is[ruleeval.UsageReporter](p),
	} {
		if !ok {
			t.Errorf("openai provider lacks %s", name)
		}
	}

	p, err = providers.New("openai", providers.Options{
		APIKey: "k", Model: "gpt-6-sol", Endpoint: "http://127.0.0.1:4000/v1", Effort: "high", MaxRulesPerRequest: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d := p.(ruleeval.Describer); d.Model() != "gpt-6-sol" || !strings.Contains(d.PromptVersion(), "/effort=high/") {
		t.Errorf("settings not passed: model %q, prompt version %q", d.Model(), d.PromptVersion())
	}
	if got := p.(ruleeval.RuleGrouper).MaxRulesPerRequest(); got != 5 {
		t.Errorf("MaxRulesPerRequest = %d, want 5", got)
	}

	for _, o := range []providers.Options{
		{APIKey: "k", Effort: "ultra"},
		{APIKey: "k", Endpoint: "http://llm.example/v1"},
	} {
		if _, err := providers.New("openai", o); err == nil {
			t.Errorf("New(openai, %+v) accepted", o)
		}
	}
}

// Triage goes in front of openai as it does of claude.
func TestNew_TriageOpenAI(t *testing.T) {
	p, err := providers.New("openai", providers.Options{APIKey: "k", Triage: &providers.TriageOptions{Provider: "jev", APIKey: fakeJevKey}})
	if err != nil {
		t.Fatal(err)
	}
	if d := p.(ruleeval.Describer); d.Model() != "jev-1.14.0+"+openai.DefaultModel {
		t.Errorf("Model = %q, want Jev before openai", d.Model())
	}
}

func is[T any](p ruleeval.Provider) bool {
	_, ok := p.(T)
	return ok
}

// fakeJevKey stands in for a Jev key; no request is sent.
const fakeJevKey = "j"

func float(f float64) *float64 { return &f }

func TestNew_Triage(t *testing.T) {
	jev := func(o providers.TriageOptions) providers.Options {
		if o.Provider == "" {
			o.Provider = "jev"
		}
		if o.APIKey == "" {
			o.APIKey = fakeJevKey
		}
		return providers.Options{APIKey: "k", Model: "claude-haiku-5-5", Triage: &o}
	}
	p, err := providers.New("claude", jev(providers.TriageOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	d, ok := p.(ruleeval.Describer)
	if !ok || d.Model() != "jev-1.14.0+claude-haiku-5-5" || !strings.Contains(d.PromptVersion(), ",t=0.05/") {
		t.Errorf("triage provider = %T, want Jev at the default threshold before Claude", p)
	}
	if _, ok := p.(ruleeval.BatchProvider); !ok {
		t.Error("triage provider should support batching")
	}

	p, err = providers.New("claude", jev(providers.TriageOptions{Model: "jev-1.14.0", Threshold: float(0.2)}))
	if err != nil {
		t.Fatal(err)
	}
	if v := p.(ruleeval.Describer).PromptVersion(); !strings.Contains(v, ",t=0.2/") {
		t.Errorf("PromptVersion = %q, want t=0.2", v)
	}
	p, err = providers.New("claude", jev(providers.TriageOptions{Threshold: float(0)}))
	if err != nil {
		t.Fatal(err)
	}
	if v := p.(ruleeval.Describer).PromptVersion(); !strings.Contains(v, ",t=0/") {
		t.Errorf("PromptVersion = %q, want an explicit zero kept", v)
	}
}

func TestNew_TriageRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		provider string
		o        providers.TriageOptions
		want     error
	}{
		"threshold 1":      {"claude", providers.TriageOptions{Provider: "jev", APIKey: "j", Threshold: float(1)}, nil},
		"model alias":      {"claude", providers.TriageOptions{Provider: "jev", APIKey: "j", Model: "jev-latest"}, nil},
		"no provider":      {"claude", providers.TriageOptions{APIKey: "j"}, providers.ErrUnknownProvider},
		"unknown":          {"claude", providers.TriageOptions{Provider: "haiku", APIKey: "j"}, providers.ErrUnknownProvider},
		"static evaluator": {"static-only", providers.TriageOptions{Provider: "jev", APIKey: "j"}, nil},
		"null evaluator":   {"", providers.TriageOptions{Provider: "jev", APIKey: "j"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			o := tc.o
			p, err := providers.New(tc.provider, providers.Options{APIKey: "k", Triage: &o})
			if err == nil || p != nil {
				t.Fatalf("New = %v, %v; want an error", p, err)
			}
			if errors.Is(err, providers.ErrStatic) {
				t.Errorf("err = %v: triage must not be dropped silently", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// An unknown triage name is a configuration error, reported before any
// provider looks for its key.
func TestNew_UnknownTriageBeforeKeys(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	for _, name := range []string{"claude", "static-only"} {
		_, err := providers.New(name, providers.Options{Triage: &providers.TriageOptions{Provider: "bogus"}})
		if !errors.Is(err, providers.ErrUnknownProvider) {
			t.Errorf("New(%q) err = %v, want ErrUnknownProvider", name, err)
		}
	}
}

func TestNew_TriageWithoutKey(t *testing.T) {
	t.Setenv("JEV_API_KEY", "")
	t.Setenv("TYPESAFE_API_KEY", "")
	_, err := providers.New("claude", providers.Options{APIKey: "k", Triage: &providers.TriageOptions{Provider: "jev"}})
	if !errors.Is(err, ruleeval.ErrUnavailable) || !strings.Contains(err.Error(), "JEV_API_KEY") {
		t.Errorf("err = %v; want ErrUnavailable naming JEV_API_KEY", err)
	}
}
