package triage

import (
	"context"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

type mapCache struct {
	mu sync.Mutex
	m  map[string]*ruleeval.EvalResponse
}

func (c *mapCache) Get(k string) (*ruleeval.EvalResponse, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok, nil
}

func (c *mapCache) Put(k string, v *ruleeval.EvalResponse) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = v
	return nil
}

func codes(res *result.Result) map[string]int {
	n := map[string]int{}
	for _, d := range res.Diagnostics {
		n[d.Code]++
	}
	return n
}

// TestEvaluator_DiffWithCache runs the triage provider through the real
// Evaluator: a cleared rule passes, a violated one is reported, and a
// rerun is served from the cache.
func TestEvaluator_DiffWithCache(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.95, 0.01, 0.04}, "E-002": {0.1, 0.8, 0.1}}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{})
	e, err := ruleeval.New(p, ruleeval.WithCache(&mapCache{m: map[string]*ruleeval.EvalResponse{}}), ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	inputs := []ruleeval.RuleInput{input("E-001"), input("E-002")}
	res := e.Evaluate(context.Background(), inputs, "+x")
	if c := codes(res); c["RE001"] != 1 || c["RE002"] != 0 {
		t.Errorf("diagnostics = %+v", res.Diagnostics)
	}
	jevCalls, claudeCalls := len(fast.asked), len(full.reqs)
	e.Evaluate(context.Background(), inputs, "+x")
	if len(fast.asked) != jevCalls || len(full.reqs) != claudeCalls {
		t.Errorf("rerun not served from the cache: %d Jev, %d Claude requests after %d, %d", len(fast.asked), len(full.reqs), jevCalls, claudeCalls)
	}
}

// TestEvaluator_JevFailureIsRE002 checks a Jev failure reports every rule
// as unjudged, not compliant.
func TestEvaluator_JevFailureIsRE002(t *testing.T) {
	p := newTriage(t, &fakeFast{err: context.DeadlineExceeded}, &fakeFull{}, Config{})
	e, err := ruleeval.New(p, ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	res := e.Evaluate(context.Background(), []ruleeval.RuleInput{input("E-001"), input("E-002")}, "+x")
	if c := codes(res); c["RE002"] != 2 {
		t.Errorf("diagnostics = %+v, want RE002 for both rules", res.Diagnostics)
	}
}

// TestEvaluator_Audit checks an audit runs through the wrapper when the
// full evaluator can audit, and is refused when it cannot.
func TestEvaluator_Audit(t *testing.T) {
	files := []ruleeval.File{{Path: "a.go", Content: "package a"}}
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.01, 0.01, 0.98}}}
	e, err := ruleeval.New(newTriage(t, fast, &fakeFull{audit: "a3"}, Config{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Audit(context.Background(), []ruleeval.RuleInput{input("E-001")}, files); err != nil {
		t.Errorf("Audit: %v", err)
	}

	e, err = ruleeval.New(newTriage(t, fast, &fakeFull{}, Config{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Audit(context.Background(), []ruleeval.RuleInput{input("E-001")}, files); err == nil {
		t.Error("Audit accepted a full evaluator that cannot audit")
	}
}
