package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

var (
	errMalformed = errors.New("malformed")
	errTruncated = errors.New("truncated")
	errTooLarge  = errors.New("schema too large")
	errDown      = errors.New("service down")
)

// call is one request the fake sender got.
type call struct {
	judge  bool
	shared string
	ids    []string
}

// fake answers extract and judge requests with scripted replies.
type fake struct {
	mu      sync.Mutex
	calls   []call
	extract func(shared string, ids []string) (string, error)
	judge   func(shared string, ids []string) (string, error)
}

func (f *fake) send(_ context.Context, system, shared, rules string, schema map[string]any, parse func(string) error) error {
	ids, _ := schema["required"].([]string)
	for _, id := range ids {
		if !strings.Contains(rules, id) {
			return fmt.Errorf("the rules block lacks %s", id)
		}
	}
	judge := system == prompt.AuditJudgeSystem()
	f.mu.Lock()
	f.calls = append(f.calls, call{judge: judge, shared: shared, ids: ids})
	f.mu.Unlock()
	reply := f.extract
	if judge {
		reply = f.judge
	}
	text, err := reply(shared, ids)
	if err != nil {
		return err
	}
	return parse(text)
}

func (f *fake) count(judge bool) int {
	n := 0
	for _, c := range f.calls {
		if c.judge == judge {
			n++
		}
	}
	return n
}

// memStore is an in-memory ruleeval.BlobStore.
type memStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

// GetBlob returns the value stored under key.
func (s *memStore) GetBlob(key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

// PutBlobs stores values.
func (s *memStore) PutBlobs(values map[string][]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range values {
		s.m[k] = v
	}
	return nil
}

func input(id string) ruleeval.RuleInput {
	return ruleeval.RuleInput{Rule: entity.Rule{ID: id, Revision: 1, State: "I", Body: "Rule " + id + " MUST hold."}, EntityID: "CMD", Scope: "global"}
}

var (
	fileA = ruleeval.File{Path: "a.go", Content: numbered(8)}
	fileB = ruleeval.File{Path: "b.go", Content: numbered(8)}
)

// partBudget fits one of fileA and fileB in a part, not both.
func partBudget() int {
	lines := splitLines(fileA.Content)
	return plan.EstimateTokens(prompt.FileSlice(fileA.Path, 1, len(lines), lines)) + plan.EstimateTokens(prompt.FilesBlock("")) + 4
}

func config(f *fake) Config {
	return Config{
		Name: "test", Model: "m", Version: "v1", MaxTokens: 100,
		MaxInputTokens: 1 << 16, MaxRulesPerRequest: 10, RequestOverheadTokens: 16,
		Send: f.send,
		PlanRules: func(_ string, _ func([]string) map[string]any, inputs []ruleeval.RuleInput) RulePlan {
			return RulePlan{Groups: [][]ruleeval.RuleInput{inputs}, Budget: partBudget()}
		},
		RunAll: func(ctx context.Context, n int, fn func(context.Context, int) error) error {
			return plan.RunAll(ctx, 1, n, fn)
		},
		ErrMalformed: errMalformed, ErrTruncated: errTruncated, ErrSchemaTooLarge: errTooLarge,
	}
}

func findingsJSON(m map[string][]prompt.Finding) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// noFindings answers every rule with no finding.
func noFindings(_ string, ids []string) (string, error) {
	m := map[string][]prompt.Finding{}
	for _, id := range ids {
		m[id] = []prompt.Finding{}
	}
	return findingsJSON(m), nil
}

// verdicts answers every rule with v, explained.
func verdicts(v ruleeval.Verdict) func(string, []string) (string, error) {
	return func(_ string, ids []string) (string, error) {
		m := map[string]Detail{}
		for _, id := range ids {
			m[id] = Detail{Verdict: string(v), Explanation: "because", Confidence: 0.9, Evidence: []Location{}}
		}
		b, _ := json.Marshal(m)
		return string(b), nil
	}
}

func run(t *testing.T, cfg Config, store ruleeval.BlobStore, inputs ...ruleeval.RuleInput) (*ruleeval.BatchResponse, error) {
	t.Helper()
	return InParts(context.Background(), cfg, ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Files: []ruleeval.File{fileA, fileB}, Store: store},
		&ruleeval.BatchResponse{Verdicts: map[string]*ruleeval.EvalResponse{}})
}

// Each part collects findings, then one request judges every rule on the
// findings of all parts and the paths of the whole set.
func TestInParts_ExtractsThenJudges(t *testing.T) {
	f := &fake{
		extract: func(shared string, ids []string) (string, error) {
			m := map[string][]prompt.Finding{}
			for _, id := range ids {
				m[id] = []prompt.Finding{}
			}
			if strings.Contains(shared, `"b.go"`) {
				m["CMD-001"] = []prompt.Finding{{Kind: prompt.FindingViolation, File: "b.go", Line: 3, Excerpt: "line 3", Note: "breaks it"}}
			}
			return findingsJSON(m), nil
		},
		judge: func(shared string, ids []string) (string, error) {
			if !strings.Contains(shared, "a.go") || !strings.Contains(shared, "breaks it") {
				return "", fmt.Errorf("judgement without the paths or the findings: %s", shared)
			}
			return verdicts(ruleeval.Violated)(shared, ids)
		},
	}
	out, err := run(t, config(f), nil, input("CMD-001"), input("CMD-002"))
	if err != nil {
		t.Fatal(err)
	}
	if f.count(false) != 2 || f.count(true) != 1 {
		t.Errorf("%d extractions and %d judgements, want 2 and 1", f.count(false), f.count(true))
	}
	if v := out.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation != "because" {
		t.Errorf("CMD-001 = %+v", v)
	}
	if len(out.Errors) != 0 {
		t.Errorf("errors: %v", out.Errors)
	}
}

// A rerun with a store reads no file and judges no rule again.
func TestInParts_StoreServesRerun(t *testing.T) {
	store := &memStore{m: map[string][]byte{}}
	f := &fake{extract: noFindings, judge: verdicts(ruleeval.Compliant)}
	if _, err := run(t, config(f), store, input("CMD-001")); err != nil {
		t.Fatal(err)
	}
	for k := range store.m {
		if !strings.HasPrefix(k, "test/audit/extract/") && !strings.HasPrefix(k, "test/audit/judge/") {
			t.Errorf("key %q does not start with the provider's name", k)
		}
	}
	f.calls = nil
	out, err := run(t, config(f), store, input("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 || out.Verdicts["CMD-001"] == nil {
		t.Errorf("rerun sent %d requests, verdict %+v", len(f.calls), out.Verdicts["CMD-001"])
	}
}

// A reply cut short is asked again for each half of the group; a single
// rule cut short fails alone.
func TestInParts_TruncatedSplits(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"truncated", errTruncated, "exceed max_tokens (100)"},
		{"schema too large", errTooLarge, "could not be asked for"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{
				extract: func(shared string, ids []string) (string, error) {
					if len(ids) > 1 || ids[0] == "CMD-003" {
						return "", tc.err
					}
					return noFindings(shared, ids)
				},
				judge: verdicts(ruleeval.Compliant),
			}
			out, err := run(t, config(f), nil, input("CMD-001"), input("CMD-002"), input("CMD-003"))
			if err != nil {
				t.Fatal(err)
			}
			if out.Verdicts["CMD-001"] == nil || out.Verdicts["CMD-002"] == nil || out.Verdicts["CMD-003"] != nil {
				t.Errorf("verdicts: %v", out.Verdicts)
			}
			if len(out.Errors) == 0 || !strings.Contains(errors.Join(out.Errors...).Error(), tc.want) {
				t.Errorf("errors = %v, want %q", out.Errors, tc.want)
			}
		})
	}
}

func TestInParts_JudgementTruncatedSplits(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{{errTruncated, "exceeds max_tokens"}, {errTooLarge, "was not judged: schema too large"}} {
		f := &fake{
			extract: noFindings,
			judge: func(shared string, ids []string) (string, error) {
				if len(ids) > 1 || ids[0] == "CMD-002" {
					return "", tc.err
				}
				return verdicts(ruleeval.Compliant)(shared, ids)
			},
		}
		out, err := run(t, config(f), nil, input("CMD-001"), input("CMD-002"))
		if err != nil {
			t.Fatal(err)
		}
		if out.Verdicts["CMD-001"] == nil || out.Verdicts["CMD-002"] != nil {
			t.Errorf("verdicts: %v", out.Verdicts)
		}
		if !strings.Contains(errors.Join(out.Errors...).Error(), tc.want) {
			t.Errorf("errors = %v, want %q", out.Errors, tc.want)
		}
	}
}

// A reply that cannot be used fails the audit with the provider's error.
func TestInParts_Malformed(t *testing.T) {
	bad := func(text string) func(string, []string) (string, error) {
		return func(string, []string) (string, error) { return text, nil }
	}
	for name, f := range map[string]*fake{
		"extract not JSON":     {extract: bad("prose"), judge: verdicts(ruleeval.Compliant)},
		"extract null":         {extract: bad(`{"CMD-001":null}`), judge: verdicts(ruleeval.Compliant)},
		"extract unknown kind": {extract: bad(`{"CMD-001":[{"kind":"rumour","file":"a.go","line":1,"excerpt":"","note":""}]}`), judge: verdicts(ruleeval.Compliant)},
		"judge not JSON":       {extract: noFindings, judge: bad("prose")},
		"judge unknown":        {extract: noFindings, judge: bad(`{"CMD-001":{"verdict":"maybe","explanation":"x","confidence":1,"evidence":[]}}`)},
	} {
		if _, err := run(t, config(f), nil, input("CMD-001")); !errors.Is(err, errMalformed) {
			t.Errorf("%s: err = %v, want malformed", name, err)
		}
	}
}

// A failed request fails the audit, at either step.
func TestInParts_RequestFails(t *testing.T) {
	down := func(string, []string) (string, error) { return "", errDown }
	for name, f := range map[string]*fake{
		"extract": {extract: down, judge: verdicts(ruleeval.Compliant)},
		"judge":   {extract: noFindings, judge: down},
	} {
		if _, err := run(t, config(f), nil, input("CMD-001")); !errors.Is(err, errDown) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A rule a part gave no findings for is not judged; findings for a rule
// not asked about are ignored.
func TestInParts_MissingAndUnrequested(t *testing.T) {
	f := &fake{
		extract: func(string, []string) (string, error) {
			return findingsJSON(map[string][]prompt.Finding{"CMD-001": {}, "CMD-999": {}}), nil
		},
		judge: func(shared string, ids []string) (string, error) {
			text, _ := verdicts(ruleeval.Compliant)(shared, ids)
			return strings.Replace(text, "{", `{"CMD-998":{"verdict":"compliant","explanation":"x","confidence":1,"evidence":[]},`, 1), nil
		},
	}
	out, err := run(t, config(f), nil, input("CMD-001"), input("CMD-002"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Verdicts["CMD-001"] == nil || out.Verdicts["CMD-002"] != nil {
		t.Errorf("verdicts: %v", out.Verdicts)
	}
	all := errors.Join(out.Errors...).Error()
	for _, want := range []string{"no findings for rule CMD-002", `unrequested rule "CMD-999"`, `unrequested rule "CMD-998"`} {
		if !strings.Contains(all, want) {
			t.Errorf("errors lack %q: %s", want, all)
		}
	}
}

// A judgement with no explanation is asked again alone, once; a rule the
// judgement leaves out gets no verdict.
func TestInParts_EmptyJudgement(t *testing.T) {
	f := &fake{
		extract: noFindings,
		judge: func(string, []string) (string, error) {
			return `{"CMD-001":{"verdict":"compliant","explanation":"","confidence":1,"evidence":[]}}`, nil
		},
	}
	out, err := run(t, config(f), nil, input("CMD-001"), input("CMD-002"))
	if err != nil {
		t.Fatal(err)
	}
	if f.count(true) != 2 || len(out.Verdicts) != 0 {
		t.Errorf("%d judgements, verdicts %v", f.count(true), out.Verdicts)
	}
	all := errors.Join(out.Errors...).Error()
	for _, want := range []string{"came back twice with no explanation", "no verdict for rule CMD-002"} {
		if !strings.Contains(all, want) {
			t.Errorf("errors lack %q: %s", want, all)
		}
	}
}

// Rules are judged in groups of MaxRulesPerRequest; a rule whose findings
// fit no request is not judged.
func TestInParts_JudgePlan(t *testing.T) {
	cfg := config(&fake{})
	cfg.MaxRulesPerRequest = 1
	f := &fake{
		extract: func(_ string, ids []string) (string, error) {
			m := map[string][]prompt.Finding{}
			for _, id := range ids {
				m[id] = []prompt.Finding{}
			}
			m["CMD-003"] = []prompt.Finding{{Kind: prompt.FindingFact, File: "a.go", Line: 1, Note: strings.Repeat("x", 1<<17)}}
			return findingsJSON(m), nil
		},
		judge: verdicts(ruleeval.Compliant),
	}
	cfg.Send = f.send
	out, err := run(t, cfg, nil, input("CMD-001"), input("CMD-002"), input("CMD-003"))
	if err != nil {
		t.Fatal(err)
	}
	if f.count(true) != 2 || out.Verdicts["CMD-003"] != nil {
		t.Errorf("%d judgements, verdicts %v", f.count(true), out.Verdicts)
	}
	if !strings.Contains(errors.Join(out.Errors...).Error(), "findings for rule CMD-003") {
		t.Errorf("errors = %v", out.Errors)
	}
}

// Nothing to send: no rule fits, or no file does.
func TestInParts_NothingToSend(t *testing.T) {
	f := &fake{extract: noFindings, judge: verdicts(ruleeval.Compliant)}
	cfg := config(f)
	cfg.PlanRules = func(string, func([]string) map[string]any, []ruleeval.RuleInput) RulePlan {
		return RulePlan{Errs: []error{errors.New("rule too large")}}
	}
	out, err := run(t, cfg, nil, input("CMD-001"))
	if err != nil || len(out.Errors) != 1 || len(f.calls) != 0 {
		t.Errorf("no group: err %v, errors %v, %d calls", err, out.Errors, len(f.calls))
	}
	cfg = config(f)
	cfg.PlanRules = func(_ string, _ func([]string) map[string]any, inputs []ruleeval.RuleInput) RulePlan {
		return RulePlan{Groups: [][]ruleeval.RuleInput{inputs}, Budget: 1}
	}
	out, err = run(t, cfg, nil, input("CMD-001"))
	if err != nil || len(out.Errors) != 2 || len(f.calls) != 0 {
		t.Errorf("no part: err %v, errors %v, %d calls", err, out.Errors, len(f.calls))
	}
}

func TestDetail_ToResponse(t *testing.T) {
	r := Detail{Verdict: "violated", Explanation: "e", Confidence: 0.5, Evidence: []Location{{File: "a.go", Line: 2, Excerpt: "x"}}}.ToResponse()
	if r.Verdict != ruleeval.Violated || r.Explanation != "e" || r.Confidence != 0.5 || len(r.Evidence) != 1 || r.Evidence[0].Line != 2 {
		t.Errorf("ToResponse = %+v", r)
	}
}
