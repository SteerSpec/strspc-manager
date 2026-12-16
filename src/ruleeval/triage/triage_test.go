package triage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// fakeFast answers every question from probs (rule ID → P(compliant),
// P(violated), P(not_applicable)) unless err is set.
type fakeFast struct {
	mu    sync.Mutex
	probs map[string][3]float64
	extra map[string]jev.Answer // answers to other questions (probes)
	err   error
	// failFrom, when positive, fails the call of that number (1-based) and
	// every later one, instead of err failing every call.
	failFrom int
	states   []any
	asked    []map[string]jev.Question
}

func (f *fakeFast) Ask(_ context.Context, state any, qs map[string]jev.Question) (*jev.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = append(f.states, state)
	f.asked = append(f.asked, qs)
	if f.err != nil && (f.failFrom == 0 || len(f.asked) >= f.failFrom) {
		return nil, f.err
	}
	resp := &jev.Response{Model: "jev-1.14.0", Answers: map[string]jev.Answer{}}
	for id := range qs {
		if a, ok := f.extra[id]; ok {
			resp.Answers[id] = a
			continue
		}
		p, ok := f.probs[id]
		if !ok {
			continue
		}
		probs := map[string]float64{"compliant": p[0], "violated": p[1], "not_applicable": p[2]}
		top := "compliant"
		for k, v := range probs {
			if v > probs[top] {
				top = k
			}
		}
		resp.Answers[id] = jev.Answer{Type: jev.TypeChoice, Choice: top, Confidence: probs[top], Probabilities: probs}
	}
	return resp, nil
}

func (f *fakeFast) Model() string { return "jev-1.14.0" }

func (f *fakeFast) Usage() ruleeval.Usage { return ruleeval.Usage{InputTokens: 100, Requests: 1} }

// fakeFull judges every rule it receives as violated and records the
// requests.
type fakeFull struct {
	mu       sync.Mutex
	verdicts map[string]ruleeval.Verdict // default violated
	reqs     []ruleeval.BatchRequest
	err      error
	audit    string
	conflict string
}

func (f *fakeFull) Evaluate(ctx context.Context, req ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	resp, err := f.EvaluateBatch(ctx, ruleeval.BatchRequest{Inputs: []ruleeval.RuleInput{req.Input()}})
	if err != nil {
		return nil, err
	}
	return resp.Verdicts[req.Rule.ID], nil
}

func (f *fakeFull) EvaluateBatch(_ context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return nil, f.err
	}
	out := &ruleeval.BatchResponse{Verdicts: map[string]*ruleeval.EvalResponse{}}
	for _, in := range req.Inputs {
		v := ruleeval.Violated
		if fv, ok := f.verdicts[in.Rule.ID]; ok {
			v = fv
		}
		out.Verdicts[in.Rule.ID] = &ruleeval.EvalResponse{Verdict: v, Explanation: "full: " + in.Rule.ID}
	}
	return out, nil
}

func (f *fakeFull) Model() string              { return "claude-haiku-5-5" }
func (f *fakeFull) PromptVersion() string      { return "v10" }
func (f *fakeFull) AuditPromptVersion() string { return f.audit }
func (f *fakeFull) Usage() ruleeval.Usage {
	return ruleeval.Usage{InputTokens: 1000, OutputTokens: 50, Requests: 2}
}
func (f *fakeFull) MaxRulesPerRequest() int       { return 40 }
func (f *fakeFull) ConflictPromptVersion() string { return f.conflict }
func (f *fakeFull) CheckConflict(context.Context, ruleeval.ConflictRequest) (*ruleeval.ConflictResponse, error) {
	return &ruleeval.ConflictResponse{Conflicts: true, Explanation: "full"}, nil
}

func (f *fakeFull) sentIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, r := range f.reqs {
		for _, in := range r.Inputs {
			ids = append(ids, in.Rule.ID)
		}
	}
	return ids
}

func input(id string) ruleeval.RuleInput {
	return ruleeval.RuleInput{
		Rule:     entity.Rule{ID: id, State: entity.StateImplemented, Body: "MUST do " + id + "."},
		EntityID: "E",
	}
}

func newTriage(t *testing.T, fast Fast, full Full, cfg Config) *Provider {
	t.Helper()
	p, err := New(fast, full, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEvaluateBatch_ClearsByThreshold(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{
		"E-001": {0.90, 0.02, 0.08}, // cleared, compliant
		"E-002": {0.05, 0.01, 0.94}, // cleared, not applicable
		"E-003": {0.80, 0.15, 0.05}, // over the threshold: to Claude
		"E-004": {0.10, 0.85, 0.05}, // violated: to Claude
	}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{Threshold: ptr(0.10)})

	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "E", Diff: "+x",
		Inputs: []ruleeval.RuleInput{input("E-001"), input("E-002"), input("E-003"), input("E-004")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(full.sentIDs(), ","); got != "E-003,E-004" {
		t.Errorf("sent to Claude: %s, want E-003,E-004", got)
	}
	want := map[string]ruleeval.Verdict{
		"E-001": ruleeval.Compliant, "E-002": ruleeval.NotApplicable,
		"E-003": ruleeval.Violated, "E-004": ruleeval.Violated,
	}
	for id, v := range want {
		got := resp.Verdicts[id]
		if got == nil || got.Verdict != v {
			t.Errorf("%s: verdict %+v, want %s", id, got, v)
		}
	}
	c := resp.Verdicts["E-001"]
	if c.Confidence != 0.98 || !strings.Contains(c.Explanation, "Jev") || !strings.Contains(c.Explanation, "0.020") {
		t.Errorf("cleared verdict = %+v", c)
	}
	if len(resp.Errors) != 0 {
		t.Errorf("Errors = %v", resp.Errors)
	}
}

func TestEvaluateBatch_AllClearedSkipsClaude(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.99, 0.0, 0.01}}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(full.reqs) != 0 {
		t.Errorf("Claude called with %d requests", len(full.reqs))
	}
	if resp.Verdicts["E-001"].Verdict != ruleeval.Compliant {
		t.Errorf("verdict = %+v", resp.Verdicts["E-001"])
	}
}

func TestEvaluateBatch_DetailCompliantClearsOnlyNotApplicable(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{
		"E-001": {0.99, 0.0, 0.01}, // compliant must be explained: to Claude
		"E-002": {0.01, 0.0, 0.99}, // not applicable: cleared
	}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		Diff: "+x", Detail: ruleeval.DetailCompliant,
		Inputs: []ruleeval.RuleInput{input("E-001"), input("E-002")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(full.sentIDs(), ","); got != "E-001" {
		t.Errorf("sent to Claude: %s, want E-001", got)
	}
	if resp.Verdicts["E-002"].Verdict != ruleeval.NotApplicable {
		t.Errorf("E-002 = %+v", resp.Verdicts["E-002"])
	}
	if full.reqs[0].Detail != ruleeval.DetailCompliant {
		t.Error("Detail not passed on to Claude")
	}
}

func TestEvaluateBatch_PassesRequestThrough(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.1, 0.8, 0.1}}}
	full := &fakeFull{audit: "a3"}
	p := newTriage(t, fast, full, Config{})
	store := memStore{}
	files := []ruleeval.File{{Path: "a.go", Content: "package a"}, {Path: "b.go", Content: "package b"}}
	_, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "E", Files: files, Store: store, Inputs: []ruleeval.RuleInput{input("E-001")},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := full.reqs[0]
	if r.EntityID != "E" || len(r.Files) != 2 || r.Store == nil || r.Diff != "" {
		t.Errorf("Claude request = %+v", r)
	}
	st, ok := fast.states[0].(map[string]any)
	if !ok {
		t.Fatalf("audit state = %T, want an object", fast.states[0])
	}
	fs, ok := st["files"].(map[string]string)
	if !ok || fs["a.go"] != "package a" || fs["b.go"] != "package b" {
		t.Errorf("audit state files = %v", st["files"])
	}
	q := fast.asked[0]["E-001"]
	if q.Type != jev.TypeChoice || !strings.Contains(fmt.Sprint(q.Instructions), "missing") {
		t.Errorf("audit question = %+v, want the audit wording", q)
	}
}

type memStore map[string][]byte

func (m memStore) GetBlob(k string) ([]byte, bool, error) { v, ok := m[k]; return v, ok, nil }
func (m memStore) PutBlobs(vs map[string][]byte) error {
	for k, v := range vs {
		m[k] = v
	}
	return nil
}

func TestEvaluateBatch_DiffQuestion(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.9, 0.0, 0.1}}}
	p := newTriage(t, fast, &fakeFull{}, Config{})
	in := input("E-001")
	in.Notes = []entity.Note{{ID: "E-001/01", Type: "rationale", Content: "Because reasons."}}
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{in}}); err != nil {
		t.Fatal(err)
	}
	st, ok := fast.states[0].(map[string]any)
	if !ok || st["diff"] != "+x" {
		t.Errorf("diff state = %v", fast.states[0])
	}
	q := fast.asked[0]["E-001"]
	text := fmt.Sprint(q.Instructions)
	for _, want := range []string{"MUST do E-001.", "Because reasons.", "diff"} {
		if !strings.Contains(text, want) {
			t.Errorf("instructions lack %q:\n%s", want, text)
		}
	}
	crit, ok := q.Criteria.(map[string]string)
	if !ok || len(crit) != 3 || crit["compliant"] == "" || crit["violated"] == "" || crit["not_applicable"] == "" {
		t.Errorf("criteria = %v", q.Criteria)
	}
}

func TestEvaluateBatch_JevFailureFailsWithoutClaude(t *testing.T) {
	for name, err := range map[string]error{
		"unavailable": fmt.Errorf("%w: jev: 401", ruleeval.ErrUnavailable),
		"other":       errors.New("jev: 500"),
	} {
		t.Run(name, func(t *testing.T) {
			full := &fakeFull{}
			p := newTriage(t, &fakeFast{err: err}, full, Config{})
			_, got := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001")}})
			if !errors.Is(got, err) {
				t.Errorf("err = %v, want %v", got, err)
			}
			if len(full.reqs) != 0 {
				t.Error("Claude called after Jev failed")
			}
		})
	}
}

// A diff or file set too large for Jev skips triage: every rule goes to
// the full evaluator, which splits what Jev cannot, and Jev is not asked
// for probes on the same state.
func TestEvaluateBatch_TooLargeForJevSkipsTriage(t *testing.T) {
	for name, req := range map[string]ruleeval.BatchRequest{
		"diff":  {EntityID: "E", Diff: "+x", Detail: ruleeval.DetailViolated},
		"audit": {EntityID: "E", Files: []ruleeval.File{{Path: "a.go", Content: "package a"}}, Detail: ruleeval.DetailCompliant},
	} {
		t.Run(name, func(t *testing.T) {
			fast := &fakeFast{err: fmt.Errorf("%w: about 300000 tokens", jev.ErrDoesNotFit)}
			full := &fakeFull{verdicts: map[string]ruleeval.Verdict{"E-001": ruleeval.Compliant}}
			p := newTriage(t, fast, full, Config{})
			req.Inputs = []ruleeval.RuleInput{input("E-001"), input("E-002")}

			resp, err := p.EvaluateBatch(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if len(full.reqs) != 1 || !reflect.DeepEqual(full.reqs[0], req) {
				t.Errorf("full evaluator got %+v, want the request unchanged", full.reqs)
			}
			if v := resp.Verdicts["E-001"]; v == nil || v.Verdict != ruleeval.Compliant || v.Explanation != "full: E-001" {
				t.Errorf("E-001 = %+v, want the full evaluator's verdict", v)
			}
			if v := resp.Verdicts["E-002"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation != "full: E-002" {
				t.Errorf("E-002 = %+v, want the full evaluator's verdict without Jev hints", v)
			}
			if len(fast.asked) != 1 {
				t.Errorf("Jev asked %d times, want once", len(fast.asked))
			}
			if len(resp.Errors) != 0 {
				t.Errorf("Errors = %v", resp.Errors)
			}
		})
	}
}

func TestEvaluateBatch_MissingAnswerGetsNoVerdict(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.9, 0.0, 0.1}}} // none for E-002
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001"), input("E-002")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := resp.Verdicts["E-002"]; ok {
		t.Error("E-002 got a verdict without a Jev answer")
	}
	if len(full.reqs) != 0 {
		t.Error("a rule Jev did not answer was sent to Claude")
	}
	if len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), "E-002") {
		t.Errorf("Errors = %v, want one naming E-002", resp.Errors)
	}
}

func TestEvaluateBatch_ClaudeFailureFailsTheBatch(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.1, 0.8, 0.1}}}
	want := errors.New("claude: boom")
	p := newTriage(t, fast, &fakeFull{err: want}, Config{})
	_, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001")}})
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestEvaluateBatch_NoInputs(t *testing.T) {
	fast := &fakeFast{}
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x"})
	if err != nil || len(resp.Verdicts) != 0 {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	if len(fast.asked) != 0 {
		t.Error("Jev asked with no rules")
	}
}

func TestEvaluate_Single(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.9, 0.0, 0.1}, "E-002": {0.1, 0.8, 0.1}}}
	p := newTriage(t, fast, &fakeFull{}, Config{})
	for id, want := range map[string]ruleeval.Verdict{"E-001": ruleeval.Compliant, "E-002": ruleeval.Violated} {
		in := input(id)
		resp, err := p.Evaluate(context.Background(), ruleeval.EvalRequest{Rule: in.Rule, EntityID: "E", Diff: "+x"})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Verdict != want {
			t.Errorf("%s: %s, want %s", id, resp.Verdict, want)
		}
	}
	if _, err := p.Evaluate(context.Background(), ruleeval.EvalRequest{Rule: input("E-009").Rule, Diff: "+x"}); err == nil {
		t.Error("no error for a rule Jev did not answer")
	}
}

// TestCapabilities checks that the wrapper keeps every optional capability
// the Evaluator and its callers find by type assertion.
func TestCapabilities(t *testing.T) {
	var p any = newTriage(t, &fakeFast{}, &fakeFull{audit: "a3", conflict: "c1"}, Config{})
	if _, ok := p.(ruleeval.BatchProvider); !ok {
		t.Error("not a BatchProvider")
	}
	if a, ok := p.(ruleeval.Auditor); !ok || a.AuditPromptVersion() == "" {
		t.Error("not an Auditor")
	}
	if _, ok := p.(ruleeval.Describer); !ok {
		t.Error("not a Describer")
	}
	if g, ok := p.(ruleeval.RuleGrouper); !ok || g.MaxRulesPerRequest() != 40 {
		t.Error("not a RuleGrouper with Claude's group size")
	}
	cc, ok := p.(ruleeval.ConflictChecker)
	if !ok || cc.ConflictPromptVersion() != "c1" {
		t.Fatal("not a ConflictChecker forwarding Claude's version")
	}
	if r, err := cc.CheckConflict(context.Background(), ruleeval.ConflictRequest{}); err != nil || !r.Conflicts {
		t.Errorf("CheckConflict = %+v, %v", r, err)
	}
	u, ok := p.(ruleeval.UsageReporter)
	if !ok {
		t.Fatal("not a UsageReporter")
	}
	if got := u.Usage(); got.InputTokens != 1100 || got.OutputTokens != 50 || got.Requests != 3 {
		t.Errorf("Usage = %+v, want both providers summed", got)
	}
}

func TestAuditPromptVersion_EmptyWhenClaudeCannotAudit(t *testing.T) {
	p := newTriage(t, &fakeFast{}, &fakeFull{}, Config{})
	if v := p.AuditPromptVersion(); v != "" {
		t.Errorf("AuditPromptVersion = %q, want empty", v)
	}
}

func TestCacheIdentity(t *testing.T) {
	base := newTriage(t, &fakeFast{}, &fakeFull{audit: "a3"}, Config{})
	if m := base.Model(); m != "jev-1.14.0+claude-haiku-5-5" {
		t.Errorf("Model = %q", m)
	}
	other := newTriage(t, &fakeFast{}, &fakeFull{audit: "a3"}, Config{Threshold: ptr(0.2)})
	if base.PromptVersion() == other.PromptVersion() {
		t.Error("PromptVersion ignores the threshold")
	}
	if base.AuditPromptVersion() == other.AuditPromptVersion() {
		t.Error("AuditPromptVersion ignores the threshold")
	}
	for _, v := range []string{base.PromptVersion(), base.AuditPromptVersion()} {
		if !strings.Contains(v, "jev") {
			t.Errorf("version %q lacks the Jev question version", v)
		}
	}
	if !strings.HasSuffix(base.PromptVersion(), "/v10") || !strings.HasSuffix(base.AuditPromptVersion(), "/a3") {
		t.Errorf("versions %q, %q do not end with Claude's", base.PromptVersion(), base.AuditPromptVersion())
	}
}

func TestNew_Validates(t *testing.T) {
	if _, err := New(nil, &fakeFull{}, Config{}); err == nil {
		t.Error("New accepted no fast provider")
	}
	if _, err := New(&fakeFast{}, nil, Config{}); err == nil {
		t.Error("New accepted no full provider")
	}
	for _, th := range []float64{-0.1, 1, 1.5, math.NaN()} {
		if _, err := New(&fakeFast{}, &fakeFull{}, Config{Threshold: &th}); err == nil {
			t.Errorf("New accepted threshold %v", th)
		}
	}
	p := newTriage(t, &fakeFast{}, &fakeFull{}, Config{})
	if p.threshold != DefaultThreshold {
		t.Errorf("Threshold = %v, want %v", p.threshold, DefaultThreshold)
	}
}

func TestEvaluateBatch_ClearsOnlyJevsChoice(t *testing.T) {
	ans := func(top string, c, v, na float64) jev.Answer {
		return jev.Answer{Type: jev.TypeChoice, Choice: top, Confidence: 0.5,
			Probabilities: map[string]float64{"compliant": c, "violated": v, "not_applicable": na}}
	}
	fast := &fakeFast{extra: map[string]jev.Answer{
		"E-001": ans("violated", 0.60, 0.01, 0.39),       // chose violated: to Claude
		"E-002": ans("not_applicable", 0.60, 0.01, 0.39), // cleared as Jev chose
	}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "E", Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001"), input("E-002")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(full.sentIDs(), ","); got != "E-001" {
		t.Errorf("sent to Claude: %s, want E-001", got)
	}
	if v := resp.Verdicts["E-002"]; v == nil || v.Verdict != ruleeval.NotApplicable {
		t.Errorf("E-002: %+v, want not_applicable", v)
	}
}

func TestEvaluate_ReportsBatchErrors(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.1, 0.8, 0.1}}, err: errors.New("jev: 500"), failFrom: 2}
	p := newTriage(t, fast, &fakeFull{}, Config{})
	in := input("E-001")
	if _, err := p.Evaluate(context.Background(), ruleeval.EvalRequest{Rule: in.Rule, EntityID: "E", Diff: "+x"}); err == nil || !strings.Contains(err.Error(), "probe") {
		t.Errorf("err = %v, want the probe failure", err)
	}
}

func ptr(f float64) *float64 { return &f }

func TestEvaluateBatch_ZeroThresholdClearsNothing(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.99, 0.0, 0.01}}}
	full := &fakeFull{}
	p := newTriage(t, fast, full, Config{Threshold: ptr(0)})
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "E", Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(full.sentIDs(), ","); got != "E-001" {
		t.Errorf("sent to Claude: %q, want E-001: a zero threshold clears nothing", got)
	}
	if v := p.PromptVersion(); !strings.Contains(v, ",t=0/") {
		t.Errorf("PromptVersion = %q, want t=0", v)
	}
}

// Jev reads the Rules a diff edits too, as context, so that it does not
// clear a rule about Notes on a Note edit seen without its Rule.
func TestEvaluateBatch_EditedRulesInTheState(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{"E-001": {0.9, 0.0, 0.1}}}
	p := newTriage(t, fast, &fakeFull{}, Config{})
	edited := []ruleeval.EditedRule{{Path: "rules/A.json", EntityID: "A", Rule: entity.Rule{ID: "A-001", State: "I", Body: "Body."}}}
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Edited: edited, Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: "+x", Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	in := input("E-001")
	if _, err := p.Evaluate(context.Background(), ruleeval.EvalRequest{Rule: in.Rule, EntityID: in.EntityID, Diff: "+x", Edited: edited}); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 2} {
		if st, _ := fast.states[i].(map[string]any); st["edited_rules"] != prompt.EditedRulesBlock(edited) {
			t.Errorf("state %d = %v, want the edited rules beside the diff", i, fast.states[i])
		}
	}
	if st, _ := fast.states[1].(map[string]any); len(st) != 1 {
		t.Errorf("state = %v, want the diff alone when it edits no rule", fast.states[1])
	}
	if text := fmt.Sprint(fast.asked[0]["E-001"].Instructions); !strings.Contains(text, "state.edited_rules") {
		t.Errorf("instructions do not say what state.edited_rules is:\n%s", text)
	}
}
