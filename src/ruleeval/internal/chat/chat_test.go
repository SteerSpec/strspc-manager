package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// script is a Transport that answers from a function of the request and
// the call number (1-based), and records every request.
type script struct {
	mu    sync.Mutex
	reqs  []Request
	reply func(req Request, call int) (*Reply, error)
}

func (s *script) Send(_ context.Context, req Request) (*Reply, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	n := len(s.reqs)
	s.mu.Unlock()
	return s.reply(req, n)
}

func text(t string) *Reply {
	return &Reply{Text: t, Usage: ruleeval.Usage{InputTokens: 100, OutputTokens: 10}}
}

func verdicts(kv ...string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func detail(v, explanation string, confidence float64) string {
	b, _ := json.Marshal(map[string]any{
		"verdict": v, "explanation": explanation, "confidence": confidence,
		"evidence": []map[string]any{{"file": "src/a.go", "line": 3, "excerpt": "x := 1"}},
	})
	return string(b)
}

// isDetail reports whether a request asks for a detail (its schema is the
// detail schema).
func isDetail(req Request) bool { return req.SchemaName == "detail" }

func rule(id string) ruleeval.RuleInput {
	return ruleeval.RuleInput{
		Rule:     entity.Rule{ID: id, Revision: 1, State: "I", Body: "Every function MUST be short."},
		EntityID: "CMD", Source: "./rules/", Scope: "global",
	}
}

const diff = "diff --git a/src/a.go b/src/a.go\n--- a/src/a.go\n+++ b/src/a.go\n@@ -1,1 +1,2 @@\n x\n+x := 1\n"

func newProvider(s *script) *Provider {
	return New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: 100000, MaxRulesPerRequest: 40, Concurrency: 2}, s)
}

func batch(t *testing.T, p *Provider, level ruleeval.Detail, inputs ...ruleeval.RuleInput) (*ruleeval.BatchResponse, error) {
	t.Helper()
	return p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Diff: diff, Detail: level})
}

func TestCompliant(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts("CMD-001", "compliant")), nil }}
	p := newProvider(s)
	resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant || len(resp.Errors) != 0 {
		t.Fatalf("resp = %+v", resp)
	}
	u := p.Usage()
	if u.Requests != 1 || u.InputTokens != 100 || u.OutputTokens != 10 {
		t.Errorf("usage = %+v", u)
	}
	req := s.reqs[0]
	if req.SchemaName != "verdicts" || len(req.Messages) != 2 || req.Messages[0].Role != "system" {
		t.Fatalf("request = %+v", req)
	}
	user := req.Messages[1].Content
	if !strings.Contains(user, "src/a.go") || !strings.Contains(user, "CMD-001") || !strings.Contains(user, "JSON Schema") {
		t.Errorf("the user turn must carry the diff, the rules and the JSON instruction:\n%s", user)
	}
}

func TestViolated_Detailed(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("violated", "x is assigned.", 0.9)), nil
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	p := newProvider(s)
	resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	v := resp.Verdicts["CMD-001"]
	if v.Verdict != ruleeval.Violated || v.Explanation == "" || len(v.Evidence) != 1 || v.Evidence[0].Line != 3 {
		t.Fatalf("verdict = %+v", v)
	}
	if u := p.Usage(); u.Requests != 2 || u.Withdrawn != 0 {
		t.Errorf("usage = %+v", u)
	}
	if !strings.Contains(s.reqs[1].Messages[1].Content, `was judged "violated"`) {
		t.Errorf("the detail request must name the verdict it details")
	}
}

func TestDetail_Withdraws(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("compliant", "Actually fine.", 0.8)), nil
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	p := newProvider(s)
	resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v.Verdict != ruleeval.Compliant || v.Evidence != nil || v.Explanation == "" {
		t.Fatalf("verdict = %+v", v)
	}
	if p.Usage().Withdrawn != 1 {
		t.Errorf("withdrawal not counted: %+v", p.Usage())
	}
}

func TestDetailCompliant(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("compliant", "Short.", 0.7)), nil
		}
		return text(verdicts("CMD-001", "compliant", "CMD-002", "not_applicable")), nil
	}}
	p := newProvider(s)
	resp, err := batch(t, p, ruleeval.DetailCompliant, rule("CMD-001"), rule("CMD-002"))
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v.Explanation == "" || len(v.Evidence) != 1 {
		t.Errorf("compliant verdict not detailed: %+v", v)
	}
	if p.Usage().Requests != 2 {
		t.Errorf("not_applicable must not be detailed: %+v", p.Usage())
	}
}

func TestReask_RecoversMalformed(t *testing.T) {
	for _, first := range []string{"Sure! Here you go.", verdicts("CMD-001", "maybe"), verdicts()} {
		s := &script{reply: func(_ Request, call int) (*Reply, error) {
			if call == 1 {
				return text(first), nil
			}
			return text("```json\n" + verdicts("CMD-001", "compliant") + "\n```"), nil
		}}
		p := newProvider(s)
		resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"))
		if err != nil {
			t.Fatalf("%q: %v", first, err)
		}
		if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant {
			t.Fatalf("%q: resp = %+v", first, resp)
		}
		if len(s.reqs) != 2 || p.Usage().Requests != 2 {
			t.Fatalf("%q: want one re-ask, got %d requests", first, len(s.reqs))
		}
		msgs := s.reqs[1].Messages
		if len(msgs) != 4 || msgs[2].Role != "assistant" || msgs[2].Content != first || !strings.Contains(msgs[3].Content, "could not be used") {
			t.Errorf("%q: the re-ask must quote the reply and say why: %+v", first, msgs)
		}
	}
}

func TestReask_OnceOnly(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) { return text("no"), nil }}
	_, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001"))
	if !errors.Is(err, ErrMalformed) || len(s.reqs) != 2 {
		t.Fatalf("err = %v after %d requests, want ErrMalformed after 2", err, len(s.reqs))
	}
}

func TestReask_MissingRuleReportedAfterSecondReply(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) {
		return text(verdicts("CMD-001", "compliant", "XYZ-009", "violated")), nil
	}}
	resp, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001"), rule("CMD-002"))
	if err != nil {
		t.Fatal(err)
	}
	joined := fmt.Sprint(resp.Errors)
	if !strings.Contains(joined, "no verdict for rule CMD-002") || !strings.Contains(joined, `unrequested rule "XYZ-009"`) {
		t.Errorf("errors = %v", resp.Errors)
	}
	if len(s.reqs) != 2 {
		t.Errorf("a missing rule is asked again once, got %d requests", len(s.reqs))
	}
}

func TestDetail_FailureKeepsVerdict(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("violated", "", 0)), nil // empty: neither confirms nor withdraws
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	resp, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v.Verdict != ruleeval.Violated || len(resp.Errors) != 1 {
		t.Fatalf("verdict = %+v errors = %v", v, resp.Errors)
	}
}

func TestDetail_UnknownVerdict(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("maybe", "Hmm.", 0.5)), nil
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	resp, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil || len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), "unknown verdict") {
		t.Fatalf("err = %v errors = %v", err, resp.Errors)
	}
}

func TestDetail_UnavailableAbortsBatch(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return nil, fmt.Errorf("%w: key revoked", ruleeval.ErrUnavailable)
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	if _, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001")); !errors.Is(err, ruleeval.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestTransportError_CountsCompletedReply(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) {
		return &Reply{Usage: ruleeval.Usage{OutputTokens: 8192}}, ErrTruncated
	}}
	p := newProvider(s)
	if _, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001")); !errors.Is(err, ErrTruncated) {
		t.Fatalf("err = %v", err)
	}
	if u := p.Usage(); u.Requests != 1 || u.OutputTokens != 8192 {
		t.Errorf("usage = %+v", u)
	}
}

func TestEvaluateBatch_EdgeCases(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts("CMD-001", "compliant")), nil }}
	p := newProvider(s)
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Inputs: []ruleeval.RuleInput{rule("CMD-001")}, Files: []ruleeval.File{}})
	if err != nil || len(resp.Verdicts) != 0 || len(s.reqs) != 0 {
		t.Errorf("an audit of no files → no request, got %+v %v", resp, err)
	}
	resp, err = p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{})
	if err != nil || len(resp.Verdicts) != 0 {
		t.Errorf("no rules → nothing, got %+v %v", resp, err)
	}
	resp, err = p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Inputs: []ruleeval.RuleInput{rule("CMD-001")}})
	if err != nil || len(resp.Verdicts) != 0 || len(s.reqs) != 0 {
		t.Errorf("empty diff → no request, got %+v %v", resp, err)
	}

	big := rule("BIG-001")
	big.Rule.Body = strings.Repeat("x", 300000)
	resp, err = batch(t, p, ruleeval.DetailViolated, big)
	if err != nil || len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), "exceeds the rules budget") {
		t.Errorf("a rule too large to send is reported: %+v %v", resp, err)
	}
}

func TestEvaluateBatch_SplitsLargeDiff(t *testing.T) {
	var b strings.Builder
	for i := range 4 {
		fmt.Fprintf(&b, "diff --git a/f%d.go b/f%d.go\n--- a/f%d.go\n+++ b/f%d.go\n@@ -0,0 +1,1 @@\n+%s\n", i, i, i, i, strings.Repeat("y", 3000))
	}
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if strings.Contains(req.Messages[1].Content, "f2.go\n---") {
			if isDetail(req) {
				return text(detail("violated", "f2 breaks it.", 0.9)), nil
			}
			return text(verdicts("CMD-001", "violated")), nil
		}
		return text(verdicts("CMD-001", "compliant")), nil
	}}
	p := New(Config{Name: "test", Model: "m", MaxInputTokens: 6000, MaxRulesPerRequest: 40, Concurrency: 1}, s)
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Inputs: []ruleeval.RuleInput{rule("CMD-001")}, Diff: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v.Verdict != ruleeval.Violated {
		t.Errorf("a violation in any chunk wins, got %+v", v)
	}
	if len(s.reqs) < 3 {
		t.Errorf("the diff did not split: %d requests", len(s.reqs))
	}
}

func TestEvaluate(t *testing.T) {
	ok := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts("CMD-001", "compliant")), nil }}
	in := rule("CMD-001")
	req := ruleeval.EvalRequest{Rule: in.Rule, EntityID: in.EntityID, Source: in.Source, Scope: in.Scope, Diff: diff}
	v, err := newProvider(ok).Evaluate(context.Background(), req)
	if err != nil || v.Verdict != ruleeval.Compliant {
		t.Fatalf("v = %+v err = %v", v, err)
	}

	missing := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts()), nil }}
	if _, err := newProvider(missing).Evaluate(context.Background(), req); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("err = %v", err)
	}

	failing := &script{reply: func(Request, int) (*Reply, error) { return nil, errors.New("boom") }}
	if _, err := newProvider(failing).Evaluate(context.Background(), req); err == nil {
		t.Error("a transport failure must be returned")
	}

	tooLarge := in
	tooLarge.Rule.Body = strings.Repeat("x", 300000)
	req.Rule = tooLarge.Rule
	if _, err := newProvider(ok).Evaluate(context.Background(), req); err == nil {
		t.Error("a rule not evaluated must be an error")
	}
}

func TestEvaluate_NoVerdict(t *testing.T) {
	// An empty diff sends nothing, so no verdict comes back.
	s := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts("CMD-001", "compliant")), nil }}
	in := rule("CMD-001")
	if _, err := newProvider(s).Evaluate(context.Background(), ruleeval.EvalRequest{Rule: in.Rule}); err == nil || !strings.Contains(err.Error(), "no verdict") {
		t.Errorf("err = %v", err)
	}
}

func TestCheckConflict(t *testing.T) {
	in := rule("CMD-002")
	in.Rule.State = "D"
	in.Overridden = &inherit.Extended{ID: "core:CMD-001", Revision: 1, Body: "Functions MUST be long."}
	s := &script{reply: func(_ Request, call int) (*Reply, error) {
		if call == 1 {
			return text(`{"conflicts": true, "explanation": ""}`), nil
		}
		return text(`{"conflicts": true, "explanation": "Short and long cannot both hold."}`), nil
	}}
	p := newProvider(s)
	resp, err := p.CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: in})
	if err != nil || !resp.Conflicts || resp.Explanation == "" {
		t.Fatalf("resp = %+v err = %v", resp, err)
	}
	if s.reqs[0].SchemaName != "conflict" || len(s.reqs) != 2 {
		t.Errorf("an empty explanation is asked again once: %d requests", len(s.reqs))
	}

	// A reply without the verdict must not pass for "no conflict", as it
	// would decoded into a bool: it is asked again, then refused.
	missing := &script{reply: func(_ Request, call int) (*Reply, error) {
		if call == 1 {
			return text(`{"explanation": "They agree."}`), nil
		}
		return text(`{"conflicts": true, "explanation": "Short and long cannot both hold."}`), nil
	}}
	if resp, err := newProvider(missing).CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: in}); err != nil || !resp.Conflicts || len(missing.reqs) != 2 {
		t.Errorf("missing conflicts field: resp %+v, err %v, %d requests", resp, err, len(missing.reqs))
	}
	never := &script{reply: func(Request, int) (*Reply, error) { return text(`{"explanation": "They agree."}`), nil }}
	if _, err := newProvider(never).CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: in}); !errors.Is(err, ErrMalformed) {
		t.Errorf("a conflict check without its verdict: err = %v", err)
	}

	bad := &script{reply: func(Request, int) (*Reply, error) { return text("{"), nil }}
	if _, err := newProvider(bad).CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: in}); !errors.Is(err, ErrMalformed) {
		t.Errorf("err = %v", err)
	}
	failing := &script{reply: func(Request, int) (*Reply, error) { return nil, errors.New("boom") }}
	if _, err := newProvider(failing).CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: in}); err == nil {
		t.Error("a transport failure must be returned")
	}
	if _, err := p.CheckConflict(context.Background(), ruleeval.ConflictRequest{Rule: rule("CMD-003")}); err == nil {
		t.Error("a rule without the rule it overrides must be refused")
	}
}

func TestDescribe(t *testing.T) {
	p := newProvider(&script{})
	if p.Model() != "m" || p.MaxRulesPerRequest() != 40 {
		t.Errorf("model %q, max rules %d", p.Model(), p.MaxRulesPerRequest())
	}
	if got := p.PromptVersion(); !strings.HasPrefix(got, "v") || !strings.Contains(got, "/chat="+Version+"/effort=low/split=100000,40,") {
		t.Errorf("PromptVersion = %q", got)
	}
	if got := p.ConflictPromptVersion(); !strings.HasPrefix(got, "conflict-") || !strings.HasSuffix(got, "/effort=low") {
		t.Errorf("ConflictPromptVersion = %q", got)
	}
}

func TestDecode(t *testing.T) {
	var m map[string]string
	for _, in := range []string{` {"a":"b"} `, "```\n{\"a\":\"b\"}\n```", "```json\n{\"a\":\"b\"}```"} {
		m = nil
		if err := decode(in, &m); err != nil || m["a"] != "b" {
			t.Errorf("decode(%q) = %v, %v", in, m, err)
		}
	}
	if err := decode("{", &m); !errors.Is(err, ErrMalformed) {
		t.Errorf("err = %v", err)
	}
}
