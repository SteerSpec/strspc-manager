// Package triage puts a cheap evaluator in front of a full one. The fast
// evaluator, TypeSafe's Jev, asks of every rule whether the diff or file
// set complies with it; a rule whose probability of being violated is under
// the threshold is cleared without the full evaluator, which judges and
// explains the rest. Jev never reports a violation: only the full evaluator
// does.
//
// A Jev failure fails the batch. No rule is sent to the full evaluator
// unless Jev judged it and did not clear it, so a rule Jev could not judge
// gets no verdict. The exception is a diff or file set too large for Jev
// (jev.ErrDoesNotFit): triage is skipped and every rule goes to the full
// evaluator, which splits what Jev cannot.
package triage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// DefaultThreshold is the probability of violation under which a rule is
// cleared, when Config.Threshold is nil. It is conservative until a
// benchmark measures Jev's false clears.
const DefaultThreshold = 0.05

// questionVersion identifies the wording of the Jev question; cache keys
// mix it in through PromptVersion and AuditPromptVersion.
const questionVersion = "q2"

// The Jev options, which are the verdict names.
const (
	optCompliant     = string(ruleeval.Compliant)
	optViolated      = string(ruleeval.Violated)
	optNotApplicable = string(ruleeval.NotApplicable)
)

// Fast is the evaluator that clears rules: a Jev client.
type Fast interface {
	// Ask sends the questions about state in one request.
	Ask(ctx context.Context, state any, questions map[string]jev.Question) (*jev.Response, error)
	// Model names the Jev model asked.
	Model() string
	// Usage returns the tokens and requests consumed so far.
	Usage() ruleeval.Usage
}

// Full is the evaluator that judges and explains the rules Fast does not
// clear. Its optional capabilities (Auditor, UsageReporter, RuleGrouper,
// ConflictChecker) are forwarded when it has them.
type Full interface {
	ruleeval.Provider
	ruleeval.BatchProvider
	ruleeval.Describer
}

// Config configures the Provider.
type Config struct {
	// Threshold is the probability of violation under which a rule is
	// cleared, in [0, 1); DefaultThreshold when nil. Zero clears nothing,
	// which leaves Jev only the probes.
	Threshold *float64
}

// Provider is a ruleeval.Provider that triages rules with Fast and sends
// the rest to Full. It is safe for concurrent use when both are.
type Provider struct {
	fast      Fast
	full      Full
	threshold float64
}

// Compile-time capability checks: the Evaluator finds them by type
// assertion, so a wrapper that misses one silently loses it.
var (
	_ ruleeval.Provider        = (*Provider)(nil)
	_ ruleeval.BatchProvider   = (*Provider)(nil)
	_ ruleeval.Auditor         = (*Provider)(nil)
	_ ruleeval.Describer       = (*Provider)(nil)
	_ ruleeval.UsageReporter   = (*Provider)(nil)
	_ ruleeval.RuleGrouper     = (*Provider)(nil)
	_ ruleeval.ConflictChecker = (*Provider)(nil)
)

// New returns a Provider that triages with fast before full.
func New(fast Fast, full Full, cfg Config) (*Provider, error) {
	if fast == nil || full == nil {
		return nil, errors.New("triage: both a fast and a full evaluator are needed")
	}
	t := DefaultThreshold
	if cfg.Threshold != nil {
		t = *cfg.Threshold
	}
	if math.IsNaN(t) || t < 0 || t >= 1 {
		return nil, fmt.Errorf("triage: threshold %v is not in [0, 1)", t)
	}
	return &Provider{fast: fast, full: full, threshold: t}, nil
}

// Model names both models, Jev's first, as cache keys need: either one
// changing changes the verdicts.
func (p *Provider) Model() string { return p.fast.Model() + "+" + p.full.Model() }

// PromptVersion combines the Jev question version, the threshold and the
// full evaluator's prompt version.
func (p *Provider) PromptVersion() string { return p.version(p.full.PromptVersion()) }

// AuditPromptVersion is PromptVersion with the full evaluator's audit
// prompt version; empty when the full evaluator cannot audit, which makes
// Evaluator.Audit refuse the provider.
func (p *Provider) AuditPromptVersion() string {
	a, ok := p.full.(ruleeval.Auditor)
	if !ok || a.AuditPromptVersion() == "" {
		return ""
	}
	return p.version(a.AuditPromptVersion())
}

func (p *Provider) version(full string) string {
	return "triage/jev=" + questionVersion + "+" + probeVersion + ",t=" + strconv.FormatFloat(p.threshold, 'g', -1, 64) + "/" + full
}

// Usage sums both evaluators' usage.
func (p *Provider) Usage() ruleeval.Usage {
	u := p.fast.Usage()
	if r, ok := p.full.(ruleeval.UsageReporter); ok {
		u.Add(r.Usage())
	}
	return u
}

// MaxRulesPerRequest is the full evaluator's, or 0 when it does not say.
func (p *Provider) MaxRulesPerRequest() int {
	if g, ok := p.full.(ruleeval.RuleGrouper); ok {
		return g.MaxRulesPerRequest()
	}
	return 0
}

// ConflictPromptVersion is the full evaluator's: Jev does not check
// conflicts. Empty, which disables the check, when it cannot.
func (p *Provider) ConflictPromptVersion() string {
	if c, ok := p.full.(ruleeval.ConflictChecker); ok {
		return c.ConflictPromptVersion()
	}
	return ""
}

// CheckConflict delegates to the full evaluator.
func (p *Provider) CheckConflict(ctx context.Context, req ruleeval.ConflictRequest) (*ruleeval.ConflictResponse, error) {
	c, ok := p.full.(ruleeval.ConflictChecker)
	if !ok {
		return nil, errors.New("triage: the full evaluator does not check conflicts")
	}
	return c.CheckConflict(ctx, req)
}

// Evaluate judges one rule through EvaluateBatch.
func (p *Provider) Evaluate(ctx context.Context, req ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	resp, err := p.EvaluateBatch(ctx, ruleeval.BatchRequest{
		EntityID: req.EntityID,
		Inputs:   []ruleeval.RuleInput{req.Input()},
		Diff:     req.Diff,
		Edited:   req.Edited,
		Files:    req.Files,
		Detail:   req.Detail,
	})
	if err != nil {
		return nil, err
	}
	// An error fails the rule even beside a verdict, as the claude
	// provider's Evaluate does: the verdict is incomplete.
	if len(resp.Errors) > 0 {
		return nil, fmt.Errorf("triage: evaluation incomplete: %w", errors.Join(resp.Errors...))
	}
	if v, ok := resp.Verdicts[req.Rule.ID]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("triage: no verdict for rule %s", req.Rule.ID)
}

// EvaluateBatch asks Jev about every rule of req, clears those under the
// threshold and sends the rest to the full evaluator with the rest of req
// unchanged. A Jev or full evaluator failure fails the batch. A rule Jev
// gives no answer for gets no verdict, and an error in the response. When
// req is too large for Jev, every rule goes to the full evaluator, with no
// probes.
func (p *Provider) EvaluateBatch(ctx context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	out := &ruleeval.BatchResponse{Verdicts: map[string]*ruleeval.EvalResponse{}}
	if len(req.Inputs) == 0 {
		return out, nil
	}
	audit := req.Files != nil
	questions := make(map[string]jev.Question, len(req.Inputs))
	for _, in := range req.Inputs {
		questions[in.Rule.ID] = question(in, audit)
	}
	resp, err := p.fast.Ask(ctx, state(req), questions)
	if errors.Is(err, jev.ErrDoesNotFit) {
		// Too large for Jev, which does not split: skip triage rather than
		// fail a change the full evaluator can judge in parts.
		return p.evaluateFull(ctx, req)
	}
	if err != nil {
		return nil, fmt.Errorf("triage: %w", err)
	}

	rest := req
	rest.Inputs = nil
	for _, in := range req.Inputs {
		id := in.Rule.ID
		a, ok := resp.Answers[id]
		if !ok || a.Type != jev.TypeChoice {
			out.Errors = append(out.Errors, fmt.Errorf("triage: Jev gave no answer for rule %s", id))
			continue
		}
		if v := p.clear(a, req.Detail, resp.Model); v != nil {
			out.Verdicts[id] = v
			continue
		}
		rest.Inputs = append(rest.Inputs, in)
	}
	if len(rest.Inputs) == 0 {
		return out, nil
	}

	full, err := p.evaluateFull(ctx, rest)
	if err != nil {
		return nil, err
	}
	for id, v := range full.Verdicts {
		out.Verdicts[id] = v
	}
	out.Errors = append(out.Errors, full.Errors...)

	// Probe the violations for hints. A probe failure keeps the verdicts
	// and is reported, which also keeps the batch out of the cache.
	if ids := violatedIDs(rest.Inputs, out.Verdicts); len(ids) > 0 {
		byID := make(map[string]ruleeval.RuleInput, len(rest.Inputs))
		for _, in := range rest.Inputs {
			byID[in.Rule.ID] = in
		}
		hints, err := p.probe(ctx, req, byID, ids)
		if errors.Is(err, jev.ErrDoesNotFit) {
			// The probes are optional: too large for Jev costs only the
			// hints.
			return out, nil
		}
		if err != nil {
			out.Errors = append(out.Errors, fmt.Errorf("triage: Jev probes failed: %w", err))
			return out, nil
		}
		for id, h := range hints {
			v := *out.Verdicts[id]
			v.Explanation += h
			out.Verdicts[id] = &v
		}
	}
	return out, nil
}

// evaluateFull sends the rules of req to the full evaluator.
func (p *Provider) evaluateFull(ctx context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	full, err := p.full.EvaluateBatch(ctx, req)
	if err != nil {
		return nil, err
	}
	if full == nil {
		return nil, errors.New("triage: the full evaluator returned no response")
	}
	return full, nil
}

// clear returns the verdict of a rule Jev clears, or nil when the rule
// goes to the full evaluator: Jev did not choose compliant or not
// applicable, its probability of violation is not under the threshold, or
// the verdict it would get must be detailed, which Jev cannot do.
func (p *Provider) clear(a jev.Answer, detail ruleeval.Detail, model string) *ruleeval.EvalResponse {
	if a.Choice != optCompliant && a.Choice != optNotApplicable {
		return nil
	}
	pv := a.Probabilities[optViolated]
	if pv >= p.threshold {
		return nil
	}
	v := ruleeval.Verdict(a.Choice)
	if detail.Covers(v) {
		return nil
	}
	return &ruleeval.EvalResponse{
		Verdict:    v,
		Confidence: 1 - pv,
		Explanation: fmt.Sprintf("Cleared by Jev triage (%s): P(violated)=%.3f, under the threshold %g; P(%s)=%.3f.",
			model, pv, p.threshold, v, a.Probabilities[string(v)]),
	}
}

// state is what Jev reads: the diff, with the Rules it edits when there
// are any, or the file set keyed by path.
func state(req ruleeval.BatchRequest) any {
	if req.Files == nil {
		st := map[string]any{"diff": req.Diff}
		if len(req.Edited) > 0 {
			st["edited_rules"] = prompt.EditedRulesBlock(req.Edited)
		}
		return st
	}
	files := make(map[string]string, len(req.Files))
	for _, f := range req.Files {
		files[f.Path] = f.Content
	}
	return map[string]any{"files": files}
}

const (
	diffInstructions = "The state holds a unified diff of a code change (state.diff). Judge whether the change complies " +
		"with the rule below. Judge only what the diff adds, removes or changes, not code it does not show. " +
		"When the state has edited_rules (state.edited_rules), they are Rules the diff edits, as the diff leaves them: " +
		"read a change to a Rule or to one of its Notes with the rest of that Rule; they are context, not rules to judge. " +
		"A rule whose source has scope local applies only to files under that source's directory."
	auditInstructions = "The state holds the files of a code base, keyed by path (state.files). Judge whether the code " +
		"as it stands complies with the rule below. Something the rule requires that is missing from the code " +
		"is a violation. A rule whose source has scope local applies only to files under that source's directory."
)

// question asks Jev whether the diff or file set complies with in.
func question(in ruleeval.RuleInput, audit bool) jev.Question {
	crit := map[string]string{
		optCompliant:     "The change touches what the rule governs and satisfies it.",
		optViolated:      "The change breaks the rule.",
		optNotApplicable: "The change touches nothing the rule governs.",
	}
	if audit {
		crit = map[string]string{
			optCompliant:     "The code satisfies the rule.",
			optViolated:      "The code breaks the rule, or lacks something the rule requires.",
			optNotApplicable: "Nothing in the code is governed by the rule.",
		}
	}
	return jev.Question{Type: jev.TypeChoice, Instructions: instructions(in, audit), Criteria: crit}
}

// instructions introduces the state, then gives the rule.
func instructions(in ruleeval.RuleInput, audit bool) string {
	intro := diffInstructions
	if audit {
		intro = auditInstructions
	}
	return intro + "\n\n" + prompt.RulesBlock([]ruleeval.RuleInput{in})
}
