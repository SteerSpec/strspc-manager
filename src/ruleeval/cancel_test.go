package ruleeval_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// blockingProvider judges the rules named in judge at once and waits for the
// context to end on any other, returning its error as a provider would.
type blockingProvider struct {
	judge map[string]bool
}

func (p *blockingProvider) Evaluate(ctx context.Context, req ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	if p.judge[req.Rule.ID] {
		return &ruleeval.EvalResponse{Verdict: ruleeval.Compliant}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// cancellingBatch judges the first batch it gets, then cancels the run.
type cancellingBatch struct {
	batchProvider
	cancel context.CancelFunc
}

func (b *cancellingBatch) EvaluateBatch(ctx context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	defer b.cancel()
	return b.batchProvider.EvaluateBatch(ctx, req)
}

// diagsByRule returns, by rule ID, the diagnostics of code naming each rule.
func diagsByRule(res *result.Result, code string, ruleIDs ...string) map[string][]result.Diagnostic {
	out := map[string][]result.Diagnostic{}
	for _, d := range res.Diagnostics {
		if d.Code != code {
			continue
		}
		for _, id := range ruleIDs {
			if strings.Contains(d.Message, "rule "+id+" ") || strings.Contains(d.Message, "rule "+id+":") {
				out[id] = append(out[id], d)
			}
		}
	}
	return out
}

// A run whose context ends before a rule is judged reports the rule as
// RE008: an Error when fail_on names its enforced state (SPCFGFAIL-005), so
// that the result is never OK with a fail_on rule unjudged, and a Warning
// otherwise. A rule judged before, served from the cache or not evaluated
// at all gets none.
func TestEvaluate_RunStoppedReportsUnjudgedRules(t *testing.T) {
	tests := []struct {
		name string
		// run evaluates the inputs and returns the result; the inputs judged
		// are ENT-001, and ENT-002 (I) and ENT-003 (P) are left unjudged.
		run func(t *testing.T, inputs []ruleeval.RuleInput, opts ...ruleeval.Option) *result.Result
		// cause is part of each RE008 message.
		cause string
	}{
		{
			name:  "cancelled",
			cause: context.Canceled.Error(),
			run: func(t *testing.T, inputs []ruleeval.RuleInput, opts ...ruleeval.Option) *result.Result {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				p := &cancellingProvider{inner: &mockProvider{}, cancelAfter: 1, cancel: cancel}
				e, err := ruleeval.New(p, opts...)
				if err != nil {
					t.Fatal(err)
				}
				return e.Evaluate(ctx, inputs, "diff")
			},
		},
		{
			name:  "deadline passed before the run",
			cause: context.DeadlineExceeded.Error(),
			run: func(t *testing.T, inputs []ruleeval.RuleInput, opts ...ruleeval.Option) *result.Result {
				ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				defer cancel()
				// Nothing is sent, so the judged rule is a cached one.
				cache := newMemCache()
				e, err := ruleeval.New(&batchProvider{}, append(opts, ruleeval.WithCache(cache))...)
				if err != nil {
					t.Fatal(err)
				}
				cache.entries[ruleeval.CacheKey(inputs[0], ruleeval.DiffHash("diff"), "test-model", "vtest")] =
					&ruleeval.EvalResponse{Verdict: ruleeval.Compliant}
				return e.Evaluate(ctx, inputs, "diff")
			},
		},
		{
			name:  "deadline passed during the run",
			cause: context.DeadlineExceeded.Error(),
			run: func(t *testing.T, inputs []ruleeval.RuleInput, opts ...ruleeval.Option) *result.Result {
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				defer cancel()
				// ENT-001 is judged; ENT-002 waits out the deadline and gets
				// RE002 from its provider error; ENT-003 is never sent.
				p := &blockingProvider{judge: map[string]bool{"ENT-001": true}}
				e, err := ruleeval.New(p, opts...)
				if err != nil {
					t.Fatal(err)
				}
				return e.Evaluate(ctx, inputs, "diff")
			},
		},
		{
			name:  "cancelled between batches",
			cause: context.Canceled.Error(),
			run: func(t *testing.T, inputs []ruleeval.RuleInput, opts ...ruleeval.Option) *result.Result {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				p := &cancellingBatch{cancel: cancel}
				p.responses = map[string]*ruleeval.EvalResponse{"ENT-001": {Verdict: ruleeval.Compliant}}
				e, err := ruleeval.New(p, opts...)
				if err != nil {
					t.Fatal(err)
				}
				// One group per rule, so that the first batch judges ENT-001 alone.
				for i := range inputs {
					inputs[i].EntityID = inputs[i].Rule.ID
				}
				return e.Evaluate(ctx, inputs, "diff")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inputs := []ruleeval.RuleInput{
				entityInput("ENT", "ENT-001", "I"),
				entityInput("ENT", "ENT-002", "I"),
				entityInput("ENT", "ENT-003", "P"),
				entityInput("ENT", "ENT-004", "D"), // not in evaluate_on
			}
			res := tc.run(t, inputs, ruleeval.WithFailOn([]string{"I"}), ruleeval.WithEvaluateStates([]string{"P", "I"}))

			if res.OK() {
				t.Fatalf("a run stopped with a fail_on rule unjudged must not be OK: %v", res.Diagnostics)
			}
			stopped := diagsByRule(res, ruleeval.CodeRunStopped, "ENT-001", "ENT-002", "ENT-003", "ENT-004")
			for _, id := range []string{"ENT-001", "ENT-004"} {
				if len(stopped[id]) != 0 {
					t.Errorf("%s got RE008, want none: %v", id, stopped[id])
				}
			}
			if got := stopped["ENT-003"]; len(got) != 1 || got[0].Severity != result.Warning {
				t.Errorf("ENT-003 (not in fail_on): want one RE008 Warning, got %v", got)
			}
			for _, d := range res.Diagnostics {
				if d.Code == ruleeval.CodeRunStopped && !strings.Contains(d.Message, tc.cause) {
					t.Errorf("RE008 message %q does not name the cause %q", d.Message, tc.cause)
				}
			}
			// ENT-002 was either never sent (RE008) or cut off in flight
			// (RE002 from the provider's error); either way it blocks, once.
			failed := diagsByRule(res, ruleeval.CodeProviderError, "ENT-002")["ENT-002"]
			got := append(stopped["ENT-002"], failed...)
			if len(got) != 1 || got[0].Severity != result.Error {
				t.Errorf("ENT-002 (in fail_on): want one RE008 or RE002 Error, got %v", got)
			}
			// A rule never sent is violated under SPCFGFAIL-005; a rule sent
			// that got no result, under SPCFGFAIL-003.
			cites := map[string]string{ruleeval.CodeRunStopped: "SPCFGFAIL-005", ruleeval.CodeProviderError: "SPCFGFAIL-003"}
			for _, d := range got {
				if want := cites[d.Code]; !strings.Contains(d.Message, want) {
					t.Errorf("%s message %q does not cite %s", d.Code, d.Message, want)
				}
			}
		})
	}
}

// A run whose context ends after every rule is judged reports nothing more.
func TestEvaluate_CancelledAfterLastRuleReportsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &cancellingProvider{inner: &mockProvider{}, cancelAfter: 1, cancel: cancel}
	e, err := ruleeval.New(p, ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	res := e.Evaluate(ctx, []ruleeval.RuleInput{entityInput("ENT", "ENT-001", "I")}, "diff")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("want no diagnostics, got %v", res.Diagnostics)
	}
}
