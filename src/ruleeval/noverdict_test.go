package ruleeval_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// A rule sent to the evaluator that gets no result is treated as violated
// when fail_on names its enforced state (SPCFGFAIL-003): its RE002 is an
// Error. Otherwise RE002 stays a Warning.
func TestEvaluate_NoVerdictFailsInFailOnState(t *testing.T) {
	providers := map[string]func() ruleeval.Provider{
		"provider error": func() ruleeval.Provider {
			return &mockProvider{errors: map[string]error{"ENT-001": errors.New("connection timeout")}}
		},
		"nil response": func() ruleeval.Provider {
			return &mockProvider{responses: map[string]*ruleeval.EvalResponse{"ENT-001": nil}}
		},
		"unrecognized verdict": func() ruleeval.Provider {
			return &mockProvider{responses: map[string]*ruleeval.EvalResponse{"ENT-001": {Verdict: "maybe"}}}
		},
		"no verdict in a batch": func() ruleeval.Provider {
			return &batchProvider{responses: map[string]*ruleeval.EvalResponse{}}
		},
		"failed batch": func() ruleeval.Provider {
			return &batchProvider{failFor: map[string]error{"ENT": errors.New("overloaded")}}
		},
	}
	for name, mk := range providers {
		for _, tc := range []struct {
			state string
			want  result.Severity
		}{
			{"I", result.Error},
			{"P", result.Warning},
		} {
			t.Run(name+"/"+tc.state, func(t *testing.T) {
				e, err := ruleeval.New(mk(), ruleeval.WithFailOn([]string{"I"}))
				if err != nil {
					t.Fatal(err)
				}
				res := e.Evaluate(context.Background(), []ruleeval.RuleInput{entityInput("ENT", "ENT-001", tc.state)}, "diff")
				var got []result.Diagnostic
				for _, d := range res.Diagnostics {
					if d.Code == ruleeval.CodeProviderError {
						got = append(got, d)
					}
				}
				if len(got) != 1 {
					t.Fatalf("want one RE002, got %v", res.Diagnostics)
				}
				if got[0].Severity != tc.want {
					t.Errorf("RE002 severity = %s, want %s: %s", got[0].Severity, tc.want, got[0].Message)
				}
			})
		}
	}
}

// A batch that reports a partial failure but judges every rule leaves no rule
// without a result: its entity-level RE002 stays a Warning.
func TestEvaluate_IncompleteBatchStaysWarning(t *testing.T) {
	bp := &batchProvider{
		responses: map[string]*ruleeval.EvalResponse{"ENT-001": {Verdict: ruleeval.Compliant}},
		errs:      []error{errors.New("a hunk was too large to send")},
	}
	e, err := ruleeval.New(bp, ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	res := e.Evaluate(context.Background(), []ruleeval.RuleInput{entityInput("ENT", "ENT-001", "I")}, "diff")
	if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != ruleeval.CodeProviderError || res.Diagnostics[0].Severity != result.Warning {
		t.Fatalf("want one RE002 Warning, got %v", res.Diagnostics)
	}
	if !res.OK() {
		t.Error("a judged rule must not fail the run")
	}
}
