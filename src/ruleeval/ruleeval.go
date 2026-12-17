// Package ruleeval provides AI-powered evaluation of code changes against
// SteerSpec rules, and audits of code as it stands (Evaluator.Audit). It
// supports pluggable providers and a static-only mode for structural checks
// without AI.
//
// A Provider evaluates one rule at a time. Providers may additionally
// implement BatchProvider (one request per entity), UsageReporter,
// Describer and Auditor; the Evaluator detects these capabilities at
// runtime.
package ruleeval

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/result"
)

const module = "rule-eval"

// Diagnostic codes emitted by rule-eval.
const (
	// CodeViolated (RE001) reports that the diff violates a rule: Error when
	// the rule's state is in fail_on, Warning otherwise.
	CodeViolated = "RE001"
	// CodeProviderError (RE002) reports that the AI provider failed for a rule
	// or entity, or returned no usable verdict: Error for a rule whose state is
	// in fail_on (SPCFGFAIL-003), Warning otherwise.
	CodeProviderError = "RE002"
	// CodeStaticOnly (RE003) reports that AI evaluation was skipped because the
	// evaluator runs in static-only mode.
	CodeStaticOnly = "RE003"
	// CodeNoDiff (RE004) reports that the diff, or the file set of an audit,
	// is empty and there is nothing to evaluate.
	CodeNoDiff = "RE004"
	// CodeStandardSkipped (RE005) warns that rules were not evaluated because
	// their Realm's kind is standard (STDRLM-011).
	CodeStandardSkipped = "RE005"
	// CodeUnsafeSkip (RE006) reports, as an Error, a rule not evaluated for that
	// kind that can block or can't be a transcription: a relabel of code rules.
	CodeUnsafeSkip = "RE006"
	// CodeRunStopped (RE008) reports a rule left unjudged because the run's
	// context was cancelled or its deadline passed before the rule was sent:
	// Error for a rule whose enforced state is in fail_on (SPCFGFAIL-005),
	// Warning otherwise.
	CodeRunStopped = "RE008"
)

// Verdict represents the evaluation outcome for a single rule.
type Verdict string

// Verdict values for rule evaluation outcomes.
const (
	// Compliant means the diff touches the rule's subject and respects it.
	Compliant Verdict = "compliant"
	// Violated means an added or changed line breaks the rule.
	Violated Verdict = "violated"
	// NotApplicable means the diff does not touch the rule's subject at all.
	NotApplicable Verdict = "not_applicable"
)

// RuleInput bundles a rule with its relevant notes for evaluation.
// The caller constructs these from entity.File data; the evaluator
// iterates over them without needing knowledge of file structure.
//
// EntityID groups rules into batch requests. Source and Scope describe the
// configured rule source the rule came from ("global" or "local") and are
// surfaced to the provider. A local rule applies only to the files under its
// source's directory (SPCFGSRC-005): the Evaluator judges it not_applicable
// itself when the diff or file set touches none of them.
type RuleInput struct {
	// Rule is the rule to evaluate.
	Rule entity.Rule
	// Notes lists the notes attached to Rule.
	Notes []entity.Note
	// EntityID is the ID of the entity that owns Rule; it groups rules into
	// batch requests.
	EntityID string
	// Source is the configured rule source the rule came from, such as a local
	// path or a github:// reference. For a local source it is the directory
	// relative to the root of the repository whose paths the diff or file set
	// gives, as in "services/billing/rules/" or "./" for the root; the
	// Evaluator matches those paths against it.
	Source string
	// Scope is the source scope, "global" or "local"; local rules are judged
	// only against files under their source directory. Evaluate and Audit
	// decide a local rule not_applicable, without the provider, when no file
	// of the subject lies under Source; a Source they can't place in the
	// repository (remote, absolute, outside the root) leaves it to the
	// provider.
	Scope string
	// Owner is the qualified ID (<realm-id>:<EUID>) of the entity whose rules
	// array holds an inherited Rule; empty for the entity's own rules.
	Owner string
	// InheritedBy is the EUID of the entity that inherits Rule (ENT-009),
	// empty for an entity's own rules. An inherited rule keeps the
	// inheriting entity's EntityID, so it is judged with that entity's rules.
	InheritedBy string
	// Overrides is the qualified ID of the inherited rule that Rule replaces
	// for its entity (RUL-009), when it replaced one: only a Published or
	// Implemented rule does (RUL-019).
	Overrides string
	// Overridden is the inherited rule Rule declares it overrides, sent as
	// context for its evaluation (RUL-020). A Draft override has it with an
	// empty Overrides: it replaces nothing, and the inherited rule is judged
	// on its own as well (RUL-018).
	Overridden *inherit.Extended
	// OverriddenReplaced is true when another rule of the entity, such as a
	// Published override that Rule is to supersede, already replaces
	// Overridden: it is then no longer in force here.
	OverriddenReplaced bool
	// Enforced is Rule's enforced state when it differs from its State, as
	// inherit.Rule.EnforcedState derives it (RUL-024). Read it through
	// EnforcedState; evaluate_on and fail_on match it (SPCFG-010).
	Enforced string
	// OverriddenBy lists the rules that replace Rule in the entities
	// inheriting it, as `<qualified rule id> (<entity title>)`; Rule does not
	// apply where those entities' subject applies.
	OverriddenBy []string
	// Extended lists the live rules named by Rule's `extends` notes, read
	// alongside Rule and not judged themselves.
	Extended []inherit.Extended
	// RealmKind is the kind of the Realm that Rule is a rule of, an inherited
	// rule's being its owner's. The Evaluator never sends a rule of kind
	// entity.KindStandard to the provider (STDRLM-011). Empty is a code Realm.
	RealmKind string
}

// EnforcedState returns the state the rule is evaluated and enforced as:
// Enforced when set, the rule's State otherwise.
func (r RuleInput) EnforcedState() string {
	if r.Enforced != "" {
		return r.Enforced
	}
	return r.Rule.State
}

// draftOverride reports whether r is a Draft rule that overrides an inherited
// rule, which it does not replace yet (RUL-018).
func (r RuleInput) draftOverride() bool {
	return r.Overridden != nil && r.Overrides == "" && r.Rule.State == entity.StateDraft
}

// RuleInputsFromEffective builds RuleInputs from the effective rule set of
// the entity entityID, as computed by inherit.Effective. Every input
// carries entityID and the kind of the Realm owning its rule; inherited rules
// also carry their owner and inheritor.
// An inherited rule whose ID is already used in the set (two Realms of the
// chain reuse an EUID) is grouped apart, under "<entityID> via <owner>",
// because verdicts are keyed by rule ID within a group.
func RuleInputsFromEffective(entityID string, rules []inherit.Rule) []RuleInput {
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		if r.InheritedBy == "" {
			seen[r.Rule.ID] = true
		}
	}
	inputs := make([]RuleInput, 0, len(rules))
	for _, r := range rules {
		in := RuleInput{Rule: r.Rule, Notes: r.Notes, EntityID: entityID, Overrides: r.Overrides, RealmKind: r.RealmKind, Enforced: r.Enforced}
		if o := r.Overridden; o != nil {
			in.Overridden = &inherit.Extended{ID: o.QualifiedID(), Revision: o.Rule.Revision, Body: o.Rule.Body}
			in.OverriddenReplaced = r.OverriddenReplaced
		}
		if r.InheritedBy != "" {
			in.Owner = r.OwnerRealm + ":" + r.Owner
			in.InheritedBy = r.InheritedBy
			if seen[r.Rule.ID] {
				in.EntityID = entityID + " via " + in.Owner
			}
			seen[r.Rule.ID] = true
		}
		inputs = append(inputs, in)
	}
	return inputs
}

// AnnotateOverriddenBy sets OverriddenBy on the inputs that are their
// entity's own rules (not inherited) in the Realm realmID, from a map of
// qualified rule ID → overriding rules such as inherit.OverriddenBy
// returns. Callers use it on the rules of a configured source whose Realm
// other evaluated entities inherit from.
func AnnotateOverriddenBy(inputs []RuleInput, realmID string, overriddenBy map[string][]string) {
	for i := range inputs {
		if inputs[i].InheritedBy != "" {
			continue
		}
		if by := overriddenBy[realmID+":"+inputs[i].Rule.ID]; len(by) > 0 {
			inputs[i].OverriddenBy = by
		}
	}
}

// AnnotateRealmKind sets RealmKind on the inputs that are their entity's own
// rules (not inherited) to kind, that of the Realm holding them, such as
// ruleresolve.ResolvedFile.RealmKind. An inherited rule keeps its owner's,
// which RuleInputsFromEffective sets.
func AnnotateRealmKind(inputs []RuleInput, kind string) {
	for i := range inputs {
		if inputs[i].InheritedBy == "" {
			inputs[i].RealmKind = kind
		}
	}
}

// AnnotateExtended sets Extended on inputs from a map of qualified rule ID →
// targets such as realmresolve returns. realmID is the Realm holding the
// inputs' own rules; an inherited rule is looked up under its owner's Realm.
func AnnotateExtended(inputs []RuleInput, realmID string, extended map[string][]inherit.Extended) {
	for i := range inputs {
		realm := realmID
		if inputs[i].InheritedBy != "" {
			realm, _, _ = strings.Cut(inputs[i].Owner, ":")
		}
		inputs[i].Extended = extended[realm+":"+inputs[i].Rule.ID]
	}
}

// RuleInputsFromFile extracts RuleInputs from an entity file, grouping
// each rule with the notes that reference it. Sub-entities are recursed and
// each input carries the ID of the entity that owns it.
func RuleInputsFromFile(f *entity.File) []RuleInput {
	if f == nil {
		return nil
	}

	notesByRef := make(map[string][]entity.Note, len(f.Notes))
	for _, n := range f.Notes {
		notesByRef[n.RuleRef] = append(notesByRef[n.RuleRef], n)
	}

	inputs := make([]RuleInput, 0, len(f.Rules))
	for _, r := range f.Rules {
		inputs = append(inputs, RuleInput{
			Rule:     r,
			Notes:    notesByRef[r.ID],
			EntityID: f.Entity.ID,
		})
	}

	for i := range f.SubEntities {
		inputs = append(inputs, RuleInputsFromFile(&f.SubEntities[i])...)
	}
	return inputs
}

// EvalRequest contains the inputs for evaluating a single rule. EntityID,
// Source and Scope mirror the RuleInput metadata so that a per-rule
// provider can restrict a local-scope rule to its source directory exactly
// as the batch path does.
type EvalRequest struct {
	// Rule is the rule to evaluate.
	Rule entity.Rule
	// Notes are the contextual notes (rationale, examples, applies_to, …).
	Notes []entity.Note
	// Diff is the code diff to evaluate. It is empty in an audit.
	Diff string
	// Files is the file set to audit instead of a diff (see Evaluator.Audit);
	// nil when a diff is evaluated.
	Files []File
	// EntityID is the ID of the entity that owns Rule.
	EntityID string
	// Source is the configured rule source the rule came from.
	Source string
	// Scope is the source scope, "global" or "local".
	Scope string
	// Owner, InheritedBy, Overrides and OverriddenBy carry the inheritance
	// metadata of the RuleInput (see RuleInput).
	Owner        string
	InheritedBy  string
	Overrides    string
	OverriddenBy []string
	// Overridden, OverriddenReplaced and Enforced carry the override context
	// (see RuleInput).
	Overridden         *inherit.Extended
	OverriddenReplaced bool
	Enforced           string
	// Extended lists the rules Rule extends (see RuleInput).
	Extended []inherit.Extended
	// Detail says which verdicts the provider details.
	Detail Detail
	// Edited lists the Rules the diff edits, sent as context and not judged
	// (see EditedRule); nil in an audit.
	Edited []EditedRule
}

// Input returns the RuleInput equivalent of the request.
func (r EvalRequest) Input() RuleInput {
	return RuleInput{
		Rule: r.Rule, Notes: r.Notes, EntityID: r.EntityID, Source: r.Source, Scope: r.Scope,
		Owner: r.Owner, InheritedBy: r.InheritedBy, Overrides: r.Overrides, OverriddenBy: r.OverriddenBy, Extended: r.Extended,
		Overridden: r.Overridden, OverriddenReplaced: r.OverriddenReplaced, Enforced: r.Enforced,
	}
}

// EvalResponse contains the AI provider's evaluation of a single rule.
type EvalResponse struct {
	// Verdict is the evaluation outcome.
	Verdict Verdict `json:"verdict"`
	// Explanation is the provider's reasoning for the verdict.
	Explanation string `json:"explanation"`
	// Confidence is the provider's certainty from 0 to 1, when reported.
	Confidence float64 `json:"confidence,omitempty"`
	// Evidence lists the diff locations that support the verdict, when any:
	// the lines that break the rule, or with DetailCompliant those that
	// satisfy it.
	Evidence []Location `json:"evidence,omitempty"`
}

// Provider is implemented by AI backends (Anthropic, OpenAI, Ollama, etc.).
type Provider interface {
	// Evaluate judges one rule against the diff in req.
	Evaluate(ctx context.Context, req EvalRequest) (*EvalResponse, error)
}

// Config holds options for the Evaluator.
type Config struct {
	// StaticOnly skips AI evaluation and runs structural checks only.
	StaticOnly bool
	// FailOn lists the state codes that produce Error severity on violation.
	FailOn map[string]bool
	// EvaluateStates lists the state codes that are evaluated at all.
	EvaluateStates map[string]bool
	// Cache is the optional verdict cache.
	Cache Cache
	// Concurrency is the max number of concurrent provider calls (default 1).
	Concurrency int
	// Observer is the optional progress observer.
	Observer Observer
	// Detail says which verdicts the provider details (default
	// DetailViolated).
	Detail Detail
	// RuleFiles are the entity files of the loaded rule sources, as the diff
	// leaves them (see WithRuleFiles).
	RuleFiles []RuleFile
}

// Option configures the Evaluator.
type Option func(*Config)

// WithStaticOnly disables AI evaluation.
func WithStaticOnly(b bool) Option {
	return func(c *Config) { c.StaticOnly = b }
}

// WithFailOn sets the rule states whose violations produce Error-severity
// diagnostics. States not in this set produce Warning-severity diagnostics.
func WithFailOn(states []string) Option {
	return func(c *Config) {
		c.FailOn = make(map[string]bool, len(states))
		for _, s := range states {
			c.FailOn[s] = true
		}
	}
}

// WithEvaluateStates sets the rule states that are sent to the provider.
// Rules in other states are skipped. Defaults to DefaultEvaluateStates.
func WithEvaluateStates(states []string) Option {
	return func(c *Config) {
		c.EvaluateStates = make(map[string]bool, len(states))
		for _, s := range states {
			c.EvaluateStates[s] = true
		}
	}
}

// WithCache enables verdict caching. The provider must implement Describer
// so that the model and prompt version can be mixed into every key; New
// returns an error otherwise.
func WithCache(cache Cache) Option {
	return func(c *Config) { c.Cache = cache }
}

// WithConcurrency sets the maximum number of concurrent provider calls.
// Values below 1 are treated as 1.
func WithConcurrency(n int) Option {
	return func(c *Config) { c.Concurrency = n }
}

// WithObserver registers an Observer for progress events.
func WithObserver(o Observer) Option {
	return func(c *Config) { c.Observer = o }
}

// WithDetail sets which verdicts the provider details. DetailCompliant
// gives every compliant verdict an explanation, a confidence and the code
// that satisfies the rule, at one more request per compliant rule; a
// promotion gate wants that evidence, a PR check does not. Evaluate reports
// no diagnostic for a compliant verdict, so the details reach a caller
// through its provider's responses. A detailed verdict is cached apart from
// an undetailed one.
func WithDetail(d Detail) Option {
	return func(c *Config) { c.Detail = d }
}

// Evaluator evaluates code changes against rules.
type Evaluator struct {
	provider Provider
	cfg      Config
}

// stateOrder lists the lifecycle state codes in lifecycle order, so that a
// message names states in a stable order.
var stateOrder = []string{
	entity.StateDraft, entity.StateAbandoned, entity.StatePublished,
	entity.StateImplemented, entity.StateRetired, entity.StateTerminated,
}

// orderedStates returns the codes of set in lifecycle order.
func orderedStates(set map[string]bool) []string {
	out := []string{}
	for _, s := range stateOrder {
		if set[s] {
			out = append(out, s)
		}
	}
	return out
}

// New creates an Evaluator with the given provider and options.
// Provider may be nil if StaticOnly is enabled; otherwise it is required.
// Returns an error if any fail_on or evaluate state code is not a valid
// lifecycle state, or if a fail_on state is not evaluated (SPCFG-013).
func New(provider Provider, opts ...Option) (*Evaluator, error) {
	cfg := Config{}
	for _, opt := range opts {
		opt(&cfg)
	}
	if provider == nil && !cfg.StaticOnly {
		return nil, fmt.Errorf("ruleeval: provider is required when StaticOnly is not enabled")
	}
	for s := range cfg.FailOn {
		if !entity.IsValidState(s) {
			return nil, fmt.Errorf("ruleeval: invalid fail_on state code: %q", s)
		}
	}
	if cfg.EvaluateStates == nil {
		WithEvaluateStates(DefaultEvaluateStates)(&cfg)
	}
	for s := range cfg.EvaluateStates {
		if !entity.IsValidState(s) {
			return nil, fmt.Errorf("ruleeval: invalid evaluate state code: %q", s)
		}
	}
	// A violation is found only by evaluating the rule, so a fail_on state
	// that evaluate_on leaves out could never fail a run (SPCFG-013). The
	// default evaluate_on is applied first (SPCFG-012).
	for _, s := range stateOrder {
		if cfg.FailOn[s] && !cfg.EvaluateStates[s] {
			return nil, fmt.Errorf("ruleeval: fail_on state %q is not in evaluate_on, so no violation of it can fail a run (fail_on %v, evaluate_on %v; SPCFG-013)",
				s, orderedStates(cfg.FailOn), orderedStates(cfg.EvaluateStates))
		}
	}
	if cfg.Detail != DetailViolated && cfg.Detail != DetailCompliant {
		return nil, fmt.Errorf("ruleeval: invalid detail level %v", cfg.Detail)
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	if cfg.Cache != nil && !cfg.StaticOnly {
		d, ok := provider.(Describer)
		if !ok {
			return nil, fmt.Errorf("ruleeval: WithCache requires a provider implementing Describer (model and prompt version are part of the cache key)")
		}
		if d.Model() == "" || d.PromptVersion() == "" {
			return nil, fmt.Errorf("ruleeval: WithCache requires a non-empty model and prompt version from the provider (got model %q, prompt version %q)", d.Model(), d.PromptVersion())
		}
	}
	return &Evaluator{provider: provider, cfg: cfg}, nil
}

// Usage returns the accumulated provider usage, or the zero Usage when the
// provider does not implement UsageReporter.
func (e *Evaluator) Usage() Usage {
	if r, ok := e.provider.(UsageReporter); ok {
		return r.Usage()
	}
	return Usage{}
}

func (e *Evaluator) observe(ev Event) {
	if e.cfg.Observer != nil {
		e.cfg.Observer.Observe(ev)
	}
}

// observedStore is the BlobStore an Evaluator forwards to its provider. It
// reports a failure of the cache to the Observer and hands the provider a
// miss instead, so that a cache failure never fails a batch or keeps its
// verdicts out of the cache.
type observedStore struct {
	store    BlobStore
	e        *Evaluator
	entityID string
}

// GetBlob returns the stored value, or a miss when the cache fails.
func (s observedStore) GetBlob(key string) ([]byte, bool, error) {
	v, ok, err := s.store.GetBlob(key)
	if err != nil {
		s.e.observe(Event{Kind: EventCacheError, EntityID: s.entityID, Err: err})
		return nil, false, nil
	}
	return v, ok, nil
}

// PutBlobs stores values, reporting a failure to the Observer only.
func (s observedStore) PutBlobs(values map[string][]byte) error {
	if err := s.store.PutBlobs(values); err != nil {
		s.e.observe(Event{Kind: EventCacheError, EntityID: s.entityID, Err: err})
	}
	return nil
}

// outcome is the per-input result collected before diagnostics are emitted
// in input order.
type outcome struct {
	resp  *EvalResponse
	err   error
	fresh bool // obtained from the provider (not the cache)
	done  bool // an outcome was recorded
}

// group is the set of pending inputs (by index) that share an entity.
type group struct {
	entityID string
	idx      []int
}

// Evaluate checks the diff against each rule input and returns diagnostics.
// Provider errors are non-fatal: they emit a warning and evaluation continues.
// If the context is cancelled or its deadline passes, the results collected
// so far are returned, and each rule left unjudged is reported as RE008: an
// Error when fail_on names its enforced state (SPCFGFAIL-005), so a stopped
// run is never OK with such a rule unjudged.
//
// Rules of a Standard Realm (RuleInput.RealmKind, STDRLM-011) and rules whose
// state is not in the evaluate set are skipped, with no verdict. The first
// are reported, as RE005 or as a blocking RE006, also in static-only mode and
// for an empty diff. A rule of a local source whose directory the diff
// touches nowhere, on either side of any file, is not_applicable without a
// request or a cache lookup, and reported as EventOutOfScope with its
// verdict (SPCFGSRC-005). Rules are
// grouped by EntityID; when the provider implements BatchProvider each
// group is sent as one request, otherwise rules are evaluated one by one.
// Groups run concurrently up to the configured concurrency; diagnostics are
// always emitted in input order.
func (e *Evaluator) Evaluate(ctx context.Context, inputs []RuleInput, diff string) *result.Result {
	res := &result.Result{}
	e.reportStandardRules(res, inputs)

	if e.cfg.StaticOnly {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     CodeStaticOnly,
			Severity: result.Info,
			Message:  "AI evaluation skipped: static-only mode",
		})
		return res
	}

	if strings.TrimSpace(diff) == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     CodeNoDiff,
			Severity: result.Info,
			Message:  "nothing to evaluate: diff is empty",
		})
		return res
	}
	e.evaluate(ctx, res, inputs, subject{diff: diff, edited: EditedRules(diff, e.cfg.RuleFiles)})
	return res
}

// Audit checks the code as it stands, the files given, against each rule
// input and returns diagnostics as Evaluate does. Where Evaluate asks
// whether a change breaks a rule, Audit asks whether the code complies, so
// something the rule requires that is missing is a violation. Files are
// sent in the order given, with their lines numbered so that evidence cites
// exact lines.
//
// The file set stands for the whole code the rules may need to see: what it
// leaves out counts as absent, so a requirement that only a left-out file
// meets is reported missing. A caller that narrows the set asserts that
// nothing outside it bears on the rules.
//
// A rule of a Standard Realm is not audited (STDRLM-011): it gets no verdict,
// and RE005 or RE006 reports it whatever else happens. A caller must never
// read the absence of a violation as compliance. A rule of a local source
// whose directory holds no file of the set is not_applicable without a
// request, as in Evaluate; one whose directory holds some is sent the whole
// set.
//
// In static-only mode Audit reports RE003, and for an empty file set RE004,
// whatever the provider. Otherwise the provider must implement Auditor with
// a non-empty audit prompt version, or Audit returns ErrAuditUnsupported
// and evaluates nothing, since a provider that ignored the files would
// judge an empty diff and pass every rule.
func (e *Evaluator) Audit(ctx context.Context, inputs []RuleInput, files []File) (*result.Result, error) {
	res := &result.Result{}
	e.reportStandardRules(res, inputs)
	if e.cfg.StaticOnly {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     CodeStaticOnly,
			Severity: result.Info,
			Message:  "AI audit skipped: static-only mode",
		})
		return res, nil
	}
	if len(files) == 0 {
		// Nothing is sent, so the provider's capability doesn't matter, as
		// for an empty diff.
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     CodeNoDiff,
			Severity: result.Info,
			Message:  "nothing to audit: the file set is empty",
		})
		return res, nil
	}
	if a, ok := e.provider.(Auditor); !ok || a.AuditPromptVersion() == "" {
		return nil, ErrAuditUnsupported
	}
	e.evaluate(ctx, res, inputs, subject{files: files})
	return res, nil
}

// subject is what rules are judged against: a diff, with the Rules it
// edits, or in an audit a file set.
type subject struct {
	diff   string
	edited []EditedRule
	files  []File
}

// audit reports whether the subject is a file set.
func (s subject) audit() bool { return s.files != nil }

// evaluate judges inputs against sub and adds the diagnostics to res, in
// input order.
func (e *Evaluator) evaluate(ctx context.Context, res *result.Result, inputs []RuleInput, sub subject) {
	outcomes := make([]outcome, len(inputs))
	keys := make([]string, len(inputs))
	groups := e.plan(inputs, sub, outcomes, keys)
	groupErrs := e.run(ctx, groups, inputs, sub, outcomes)

	planned := make([]bool, len(inputs))
	for _, g := range groups {
		for _, i := range g.idx {
			planned[i] = true
		}
	}
	for i, input := range inputs {
		o := outcomes[i]
		failOn := e.cfg.FailOn[input.EnforcedState()]
		if !o.done {
			// Not evaluated, or to be sent but never reached because the
			// context ended: the latter is no verdict, and never silent.
			if planned[i] {
				res.Add(runStopped(input.Rule.ID, context.Cause(ctx), failOn))
			}
			continue
		}
		if o.err != nil {
			res.Add(providerError(input.Rule.ID, o.err, failOn))
			continue
		}
		if o.resp == nil {
			res.Add(providerError(input.Rule.ID, fmt.Errorf("provider returned nil response without error"), failOn))
			continue
		}
		switch o.resp.Verdict {
		case Compliant, NotApplicable:
			// no diagnostic
		case Violated:
			sev := result.Warning
			if failOn {
				sev = result.Error
			}
			d := result.Diagnostic{
				Module:   module,
				Code:     CodeViolated,
				Severity: sev,
				Message:  fmt.Sprintf("rule %s violated: %s", input.Rule.ID, o.resp.Explanation),
			}
			if len(o.resp.Evidence) > 0 {
				d.Path = o.resp.Evidence[0].File
				d.Line = o.resp.Evidence[0].Line
			}
			res.Add(d)
		default:
			res.Add(providerError(input.Rule.ID, fmt.Errorf("unrecognized verdict %q", o.resp.Verdict), failOn))
			continue
		}
		if o.fresh && e.cfg.Cache != nil {
			if err := e.cfg.Cache.Put(keys[i], o.resp); err != nil {
				e.observe(Event{Kind: EventCacheError, RuleID: input.Rule.ID, Err: err})
			}
		}
	}

	for _, ge := range groupErrs {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     CodeProviderError,
			Severity: result.Warning,
			Message:  fmt.Sprintf("evaluation incomplete for entity %s: %v", ge.entityID, ge.err),
		})
	}
	e.reportConflicts(ctx, res, inputs)
}

// plan filters inputs by state, decides the rules of a local source that
// the subject does not reach (SPCFGSRC-005), consults the cache and groups
// the remaining inputs by entity in first-seen order.
func (e *Evaluator) plan(inputs []RuleInput, sub subject, outcomes []outcome, keys []string) []group {
	var model, promptVersion, diffHash string
	if e.cfg.Cache != nil {
		d := e.provider.(Describer) // enforced by New
		model, promptVersion = d.Model(), d.PromptVersion()
		if sub.audit() {
			// An audit verdict answers another question with another prompt,
			// so it never shares a key with a diff verdict.
			promptVersion = e.provider.(Auditor).AuditPromptVersion() // checked by Audit
		}
		if e.cfg.Detail != DetailViolated {
			// A detailed verdict and an undetailed one are different results.
			// The default adds nothing, so its keys don't depend on the option.
			promptVersion += "/detail=" + e.cfg.Detail.String()
		}
		diffHash = editedDiffHash(sub.diff, sub.edited)
		if sub.audit() {
			diffHash = "files:" + FilesHash(sub.files)
		}
	}

	var groups []group
	byEntity := map[string]int{}
	paths := &scopePaths{sub: sub}
	for i, in := range inputs {
		// Before the cache, which may hold a verdict from before the kind was known.
		if in.RealmKind == entity.KindStandard {
			e.observe(Event{Kind: EventStandardRule, EntityID: in.EntityID, RuleID: in.Rule.ID})
			continue
		}
		if !e.cfg.EvaluateStates[in.EnforcedState()] {
			e.observe(Event{Kind: EventSkipped, EntityID: in.EntityID, RuleID: in.Rule.ID})
			continue
		}
		// Before the cache too, which may hold a verdict the provider gave on
		// files outside the rule's scope. Deciding again costs nothing, so the
		// verdict is not cached.
		if resp := outOfScope(in, paths); resp != nil {
			outcomes[i] = outcome{resp: resp, done: true}
			e.observe(Event{Kind: EventOutOfScope, EntityID: in.EntityID, RuleID: in.Rule.ID, Response: resp})
			continue
		}
		if e.cfg.Cache != nil {
			keys[i] = CacheKey(in, diffHash, model, promptVersion)
			resp, ok, err := e.cfg.Cache.Get(keys[i])
			switch {
			case err != nil:
				e.observe(Event{Kind: EventCacheError, RuleID: in.Rule.ID, Err: err})
			case ok && resp != nil:
				outcomes[i] = outcome{resp: resp, done: true}
				e.observe(Event{Kind: EventCacheHit, RuleID: in.Rule.ID})
				continue
			default:
				e.observe(Event{Kind: EventCacheMiss, RuleID: in.Rule.ID})
			}
		}
		gi, seen := byEntity[in.EntityID]
		if !seen {
			gi = len(groups)
			byEntity[in.EntityID] = gi
			groups = append(groups, group{entityID: in.EntityID})
		}
		groups[gi].idx = append(groups[gi].idx, i)
	}
	return groups
}

type groupError struct {
	entityID string
	err      error
}

// run evaluates every group, concurrently up to cfg.Concurrency, writing
// into outcomes. It stops scheduling new groups once ctx is cancelled.
// Group errors are returned in group (first-seen entity) order regardless
// of which goroutine finished first, so diagnostics stay deterministic.
func (e *Evaluator) run(ctx context.Context, groups []group, inputs []RuleInput, sub subject, outcomes []outcome) []groupError {
	var (
		perGroup = make([][]groupError, len(groups)) // each goroutine owns one slot
		wg       sync.WaitGroup
		sem      = make(chan struct{}, e.cfg.Concurrency)
	)
	for gi, g := range groups {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(gi int, g group) {
			defer wg.Done()
			defer func() { <-sem }()
			perGroup[gi] = e.runGroup(ctx, g, inputs, sub, outcomes)
		}(gi, g)
	}
	wg.Wait()

	var groupErrs []groupError
	for _, errs := range perGroup {
		groupErrs = append(groupErrs, errs...)
	}
	return groupErrs
}

// runGroup evaluates one entity's pending rules. Each goroutine writes only
// to the outcome slots it owns, so no locking is needed on outcomes.
func (e *Evaluator) runGroup(ctx context.Context, g group, inputs []RuleInput, sub subject, outcomes []outcome) []groupError {
	ids := make([]string, len(g.idx))
	for n, i := range g.idx {
		ids[n] = inputs[i].Rule.ID
	}

	bp, ok := e.provider.(BatchProvider)
	if !ok {
		for _, i := range g.idx {
			if ctx.Err() != nil {
				return nil
			}
			in := inputs[i]
			resp, err := e.provider.Evaluate(ctx, EvalRequest{
				Rule: in.Rule, Notes: in.Notes, Diff: sub.diff, Files: sub.files,
				EntityID: in.EntityID, Source: in.Source, Scope: in.Scope,
				Owner: in.Owner, InheritedBy: in.InheritedBy, Overrides: in.Overrides, OverriddenBy: in.OverriddenBy, Extended: in.Extended,
				Overridden: in.Overridden, OverriddenReplaced: in.OverriddenReplaced, Enforced: in.Enforced,
				Detail: e.cfg.Detail, Edited: sub.edited,
			})
			e.observe(Event{Kind: EventProviderCall, EntityID: g.entityID, RuleIDs: []string{in.Rule.ID}, Err: err})
			outcomes[i] = outcome{resp: resp, err: err, fresh: err == nil, done: true}
		}
		return nil
	}

	if ctx.Err() != nil {
		return nil
	}
	req := BatchRequest{EntityID: g.entityID, Diff: sub.diff, Edited: sub.edited, Files: sub.files, Detail: e.cfg.Detail, Inputs: make([]RuleInput, 0, len(g.idx))}
	if bs, ok := e.cfg.Cache.(BlobStore); ok && sub.audit() {
		req.Store = observedStore{store: bs, e: e, entityID: g.entityID}
	}
	for _, i := range g.idx {
		req.Inputs = append(req.Inputs, inputs[i])
	}
	resp, err := bp.EvaluateBatch(ctx, req)
	e.observe(Event{Kind: EventProviderCall, EntityID: g.entityID, RuleIDs: ids, Err: err})
	if err == nil && resp == nil {
		err = fmt.Errorf("provider returned nil batch response without error")
	}
	if err != nil {
		for _, i := range g.idx {
			outcomes[i] = outcome{err: err, done: true}
		}
		return nil
	}
	// Verdicts from a partially evaluated batch (for example a hunk that
	// was too large to send) are not cached, so that a rerun evaluates
	// again and surfaces the same warning instead of silently succeeding.
	cacheable := len(resp.Errors) == 0
	for _, i := range g.idx {
		v, found := resp.Verdicts[inputs[i].Rule.ID]
		if !found || v == nil {
			outcomes[i] = outcome{err: fmt.Errorf("provider returned no verdict"), done: true}
			continue
		}
		outcomes[i] = outcome{resp: v, fresh: cacheable, done: true}
	}
	var gerrs []groupError
	for _, pe := range resp.Errors {
		gerrs = append(gerrs, groupError{entityID: g.entityID, err: pe})
	}
	return gerrs
}

// providerError reports a rule sent to the provider that got no result. When
// fail_on names the rule's enforced state, the rule is treated as violated
// (SPCFGFAIL-003): the diagnostic is an Error.
func providerError(ruleID string, err error, failOn bool) result.Diagnostic {
	d := result.Diagnostic{
		Module:   module,
		Code:     CodeProviderError,
		Severity: result.Warning,
		Message:  fmt.Sprintf("evaluation failed for rule %s: %v", ruleID, err),
	}
	if failOn {
		d.Severity = result.Error
		d.Message += failOnSuffix("SPCFGFAIL-003")
	}
	return d
}

// failOnSuffix ends the message of a diagnostic made an Error because the
// rule got no result and fail_on names its enforced state; coreRule is the
// core rule that makes it violated.
func failOnSuffix(coreRule string) string {
	return "; treated as violated because fail_on names its state (" + coreRule + ")"
}

// runStopped reports a rule to be sent to the provider that the run never
// reached because its context ended, with cause the context's cause. It is
// an Error when fail_on names the rule's enforced state (SPCFGFAIL-005).
func runStopped(ruleID string, cause error, failOn bool) result.Diagnostic {
	d := result.Diagnostic{
		Module:   module,
		Code:     CodeRunStopped,
		Severity: result.Warning,
		Message:  fmt.Sprintf("rule %s not evaluated: the run stopped before it was judged (%v)", ruleID, cause),
	}
	if failOn {
		d.Severity = result.Error
		d.Message += failOnSuffix("SPCFGFAIL-005")
	}
	return d
}
