package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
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

// A re-ask carries the first reply. One that would go over MaxInputTokens
// is not sent: the first reply is taken as the last, so a reply that
// leaves a rule out keeps the verdicts it gives and one that is not JSON
// fails as it would after a second try.
func TestReask_NotSentOverTheInputBudget(t *testing.T) {
	const maxInput = 6000
	pad := strings.Repeat(" ", 4*maxInput)
	for _, tc := range []struct {
		name  string
		first string
	}{
		{"missing rule", `{"CMD-001": "compliant"` + pad + `}`},
		{"prose", "Sure!" + pad + "Here you go."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &script{reply: func(Request, int) (*Reply, error) { return text(tc.first), nil }}
			p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
			resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"), rule("CMD-002"))
			if len(s.reqs) != 1 {
				t.Fatalf("%d requests, want no re-ask", len(s.reqs))
			}
			if tc.name == "prose" {
				if !errors.Is(err, ErrMalformed) || !strings.Contains(err.Error(), "not asked again") {
					t.Fatalf("err = %v, want ErrMalformed, not asked again", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant {
				t.Errorf("CMD-001 = %+v, want compliant", v)
			}
			if joined := fmt.Sprint(resp.Errors); !strings.Contains(joined, "no verdict for rule CMD-002") {
				t.Errorf("errors = %v, want CMD-002 reported", resp.Errors)
			}
		})
	}
}

// The re-ask guard counts a request's framing as the planner does: a
// re-ask whose messages and schema fit MaxInputTokens but not with the
// framing is not sent, and one that fits with it is.
func TestReask_GuardCountsTheFraming(t *testing.T) {
	const user = "Judge CMD-001."
	schema := prompt.VerdictSchema([]string{"CMD-001"})
	first := `{"CMD-001": "maybe"}`
	cerr := fmt.Errorf("%w: rule CMD-001 has unknown verdict %q", ErrMalformed, "maybe")
	again := Request{Messages: []Message{
		{Role: "system", Content: prompt.System()},
		{Role: "user", Content: user + "\n" + jsonInstruction(schema)},
		{Role: "assistant", Content: first},
		{Role: "user", Content: reask(cerr)},
	}, Schema: schema}
	sent, framed := sentTokens(again), requestTokens(again)
	if framed <= sent {
		t.Fatalf("the framing adds nothing: %d <= %d", framed, sent)
	}
	for _, tc := range []struct {
		maxInput int
		reasked  bool
	}{{sent, false}, {framed - 1, false}, {framed, true}} {
		s := &script{reply: func(_ Request, call int) (*Reply, error) {
			if call == 1 {
				return text(first), nil
			}
			return text(verdicts("CMD-001", "compliant")), nil
		}}
		p := New(Config{Name: "test", Model: "m", MaxInputTokens: tc.maxInput}, s)
		err := p.ask(context.Background(), prompt.System(), user, "verdicts", schema, func(text string, _ bool) error {
			var v map[string]string
			if err := decode(text, &v); err != nil {
				return err
			}
			if !valid(v["CMD-001"]) {
				return cerr
			}
			return nil
		})
		if got := len(s.reqs) == 2; got != tc.reasked {
			t.Errorf("MaxInputTokens %d: asked again = %v, want %v (err %v)", tc.maxInput, got, tc.reasked, err)
		}
		if tc.reasked && err != nil {
			t.Errorf("MaxInputTokens %d: err = %v", tc.maxInput, err)
		}
		if !tc.reasked && !errors.Is(err, ErrMalformed) {
			t.Errorf("MaxInputTokens %d: err = %v, want ErrMalformed", tc.maxInput, err)
		}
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
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{})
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
	p := New(Config{Name: "test", Model: "m", MaxInputTokens: 6400, MaxRulesPerRequest: 40, Concurrency: 1}, s)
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
	// A verdict planned before the judge plan counted the schema twice
	// (plan 2, strspc-manager-8iyk), before rules were grouped on their
	// verdict request alone (plan 3, strspc-manager-i9wo) or before the
	// tags of the diff or files block and the newlines joining a request's
	// blocks were budgeted (plan 4, strspc-manager-vho8) must not be reused.
	if got := p.PromptVersion(); !strings.HasSuffix(got, ",plan=5") {
		t.Errorf("PromptVersion = %q, want planner 5", got)
	}
	// The audit planner has its own version, so a change to it alone leaves
	// diff verdicts cached. Until it changes, the audit version is the one
	// made before it was counted, so no cached audit is invalidated.
	if got, want := p.AuditPromptVersion(), "audit-"+prompt.AuditVersion+"+"+p.PromptVersion(); got != want {
		t.Errorf("AuditPromptVersion = %q, want %q", got, want)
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

// budgetScript answers every rule violated, so that each is detailed, and
// gives each rule of an extraction findings findings. With missFirst, the
// first verdict reply leaves a rule out, so that it is asked again.
func budgetScript(findings int, missFirst bool) *script {
	return verdictScript("violated", findings, missFirst)
}

// verdictScript is budgetScript answering every rule v.
func verdictScript(v string, findings int, missFirst bool) *script {
	var once sync.Once
	return &script{reply: func(req Request, _ int) (*Reply, error) {
		ids := requiredIDs(req)
		switch {
		case req.Messages[0].Content == prompt.AuditExtractSystem():
			m := map[string][]prompt.Finding{}
			for _, id := range ids {
				fs := []prompt.Finding{}
				for k := range findings {
					fs = append(fs, prompt.Finding{Kind: prompt.FindingFact, File: "src/f0.go", Line: k + 1, Excerpt: "x := someFunctionCall(argument)", Note: "a fact about the code"})
				}
				m[id] = fs
			}
			b, _ := json.Marshal(m)
			return text(string(b)), nil
		case req.Messages[0].Content == prompt.AuditJudgeSystem():
			return text(judgement(ids, v)), nil
		case isDetail(req):
			return text(detail(v, "Broken.", 0.9)), nil
		}
		m := map[string]string{}
		for i, id := range ids {
			skip := false
			if missFirst && i == 0 {
				once.Do(func() { skip = true })
			}
			if !skip {
				m[id] = v
			}
		}
		b, _ := json.Marshal(m)
		return text(string(b)), nil
	}}
}

// sentTokens estimates the text a request sends: every message and the
// schema, which ask also quotes in the JSON instruction. It leaves out the
// framing, which requestTokens counts.
func sentTokens(req Request) int {
	n := schemaTokens(req.Schema)
	for _, m := range req.Messages {
		n += plan.EstimateTokens(m.Content)
	}
	return n
}

// checkFits fails unless every request the script received fits maxInput,
// counted as the planner counts it (requestTokens): its text, its schema
// and the framing.
func checkFits(t *testing.T, s *script, maxInput int) {
	t.Helper()
	for i, req := range s.reqs {
		if n := requestTokens(req); n > maxInput {
			t.Errorf("request %d (%s): ~%d tokens, over MaxInputTokens %d", i+1, req.SchemaName, n, maxInput)
		}
	}
}

// lineDiff returns a one-file diff adding n short lines.
func lineDiff(path string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n", path, path, path, path, n)
	for range n {
		b.WriteString("+x := someFunctionCall(argument)\n")
	}
	return b.String()
}

// verdictCost is what in costs in a verdict request: its rules block and
// its schema, twice.
func verdictCost(in ruleeval.RuleInput) int {
	return plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in})) + 2*schemaTokens(prompt.VerdictSchema([]string{in.Rule.ID}))
}

// noteRule returns CMD-001 with the longest rationale note that keeps its
// verdict cost within limit tokens.
func noteRule(t *testing.T, limit int) ruleeval.RuleInput {
	t.Helper()
	var fit ruleeval.RuleInput
	for n := 1; ; n++ {
		in := rule("CMD-001")
		in.Notes = []entity.Note{{ID: "CMD-001/01", RuleRef: "CMD-001", Type: "rationale", Content: strings.Repeat("why ", n)}}
		if verdictCost(in) > limit {
			if n == 1 {
				t.Fatalf("no rule fits %d tokens", limit)
			}
			return fit
		}
		fit = in
	}
}

// Rules are grouped on what they cost in the verdict request: a rule's
// detail request goes out alone, so its cost does not crowd the other rules
// out of the group (strspc-manager-i9wo). Forty rules next to a ~5k-token
// diff or file set are grouped as if no rule were detailed: one verdict
// request at 50k input tokens, two at 20k, where their schema, counted
// twice, outgrows half a request. Every request, each rule's detail
// included, still fits.
func TestEvaluateBatch_GroupsRulesOnTheirVerdictCost(t *testing.T) {
	inputs := make([]ruleeval.RuleInput, 40)
	for i := range inputs {
		inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1))
	}
	for _, maxInput := range []int{20000, 50000} {
		for _, files := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/files=%v", maxInput, files), func(t *testing.T) {
				req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: ruleeval.DetailViolated}
				if files {
					req.Files = []ruleeval.File{{Path: "src/a.go", Content: strings.Repeat("x := someFunctionCall(argument)\n", 300)}}
				} else {
					req.Diff = lineDiff("src/a.go", 300)
				}
				s := budgetScript(0, false)
				p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: len(inputs), Concurrency: 1}, s)
				resp, err := p.EvaluateBatch(context.Background(), req)
				if err != nil || len(resp.Errors) != 0 {
					t.Fatalf("err = %v, errors = %v", err, resp.Errors)
				}
				var groups [][]string
				for _, r := range s.reqs {
					if r.SchemaName == "verdicts" {
						groups = append(groups, requiredIDs(r))
					}
				}
				want, _, _, _ := p.planRules(modeFor(req).system, prompt.VerdictSchema, nil, reasks{}, inputs)
				if len(groups) != len(want) {
					t.Errorf("verdict requests asked for %d groups, want %d, as without detail requests", len(groups), len(want))
				}
				if maxInput == 50000 && len(groups) != 1 {
					t.Errorf("verdict requests asked for %d groups, want all %d rules in one", len(groups), len(inputs))
				}
				for _, in := range inputs {
					if v := resp.Verdicts[in.Rule.ID]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation == "" {
						t.Errorf("%s = %+v, want a detailed violation", in.Rule.ID, v)
					}
				}
				checkFits(t, s, maxInput)
			})
		}
	}
}

// A rule whose verdict request fits its half of a request is judged, even
// when its detail request costs more than that half: the detail request
// goes out alone, and the diff keeps what it leaves (strspc-manager-i9wo).
func TestEvaluateBatch_JudgesARuleWhoseDetailRequestFits(t *testing.T) {
	const maxInput = 8000
	available := maxInput - plan.EstimateTokens(prompt.System()) - requestOverheadTokens - joinTokens
	in := noteRule(t, available/2)
	if d := modeFor(ruleeval.BatchRequest{}).detailTokens(in); d <= available/2 || d > available*3/4 {
		t.Fatalf("the detail request (~%d tokens) does not fall between %d and %d", d, available/2, available*3/4)
	}
	s := budgetScript(0, false)
	p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
	resp, err := batch(t, p, ruleeval.DetailViolated, in)
	if err != nil || len(resp.Errors) != 0 {
		t.Fatalf("err = %v, errors = %v", err, resp.Errors)
	}
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation == "" {
		t.Errorf("CMD-001 = %+v, want a detailed violation", v)
	}
	checkFits(t, s, maxInput)
}

// A rule too large to send is reported with the cost that kept it out: its
// verdict request when that exceeds half of a request, its detail request
// when that would leave the diff less than a quarter.
func TestEvaluateBatch_ReportsTheCostOfARuleTooLarge(t *testing.T) {
	const available = 1600
	maxInput := plan.EstimateTokens(prompt.System()) + requestOverheadTokens + joinTokens + available
	big := rule("BIG-001")
	big.Rule.Body = strings.Repeat("x", 4*available)
	heavy := noteRule(t, available/2)
	detailCost := modeFor(ruleeval.BatchRequest{}).detailTokens(heavy)
	if detailCost <= available*3/4 {
		t.Fatalf("the detail request (~%d tokens) fits %d", detailCost, available*3/4)
	}
	for _, tc := range []struct {
		name string
		in   ruleeval.RuleInput
		want string
	}{
		{"verdict", big, fmt.Sprintf("rule BIG-001 (~%d tokens with notes) exceeds the rules budget of ~%d tokens", verdictCost(big), available/2)},
		{"detail", heavy, fmt.Sprintf("rule CMD-001 (~%d tokens in its detail request) exceeds the rules budget of ~%d tokens for a detail request", detailCost, available*3/4)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := budgetScript(0, false)
			p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
			resp, err := batch(t, p, ruleeval.DetailViolated, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), tc.want) {
				t.Errorf("errors = %v, want one containing %q", resp.Errors, tc.want)
			}
			if len(s.reqs) != 0 || len(resp.Verdicts) != 0 {
				t.Errorf("%d requests, verdicts %v, want none", len(s.reqs), resp.Verdicts)
			}
		})
	}
}

// Whatever the rules, notes, diff or files, no request exceeds
// MaxInputTokens, its framing counted: verdicts, re-asks, details,
// extractions and judgements alike. Notes reach past the rules budget at
// the smaller limits, so rules near both refusal thresholds are planned
// too.
func TestEvaluateBatch_RequestsFitMaxInput(t *testing.T) {
	for seed := range int64(8) {
		requestsFit(t, seed)
	}
}

// requestsFit plans and runs the random batches of seed and checks that
// every request fits.
func requestsFit(t *testing.T, seed int64) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	for range 25 {
		maxInput := []int{6000, 8000, 12000, 30000}[rng.Intn(4)]
		inputs := make([]ruleeval.RuleInput, 1+rng.Intn(50))
		for i := range inputs {
			inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1))
			if rng.Intn(2) == 0 {
				inputs[i].Notes = []entity.Note{{ID: inputs[i].Rule.ID + "/01", RuleRef: inputs[i].Rule.ID, Type: "rationale", Content: strings.Repeat("why ", rng.Intn(1500))}}
			}
		}
		level := ruleeval.DetailViolated
		if rng.Intn(2) == 0 {
			level = ruleeval.DetailCompliant
		}
		req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: level}
		if rng.Intn(2) == 0 {
			for f := range 1 + rng.Intn(4) {
				req.Diff += lineDiff(fmt.Sprintf("src/f%d.go", f), rng.Intn(400))
			}
		} else {
			for f := range 1 + rng.Intn(4) {
				req.Files = append(req.Files, ruleeval.File{Path: fmt.Sprintf("src/f%d.go", f), Content: strings.Repeat("x := someFunctionCall(argument)\n", rng.Intn(1200))})
			}
		}
		s := budgetScript(rng.Intn(6), rng.Intn(3) == 0)
		p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
		if _, err := p.EvaluateBatch(context.Background(), req); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		checkFits(t, s, maxInput)
	}
}

// A diff or file set that fills a request to the last byte its budget
// leaves still fits every request it is sent in, the framing counted: the
// tags of its block and the newlines that join the blocks of a request are
// counted with the rest (strspc-manager-vho8). Each verdict request is
// asked again, and with emptyDetail the first detail request too, as its
// reply comes back empty (strspc-manager#338): the budget leaves room for
// both re-asks, which are sent. One rule makes its detail request the
// largest, forty rules their verdict request. Rule bodies of both
// parities have the estimates round both ways.
func TestEvaluateBatch_FilledBudgetFits(t *testing.T) {
	for _, n := range []int{1, 40} {
		// Forty rules take one request at 30000 tokens.
		maxInput := map[int]int{1: 8000, 40: 30000}[n]
		for i, v := range []string{"violated", "compliant", "violated", "compliant"} {
			pad := i / 2
			inputs := make([]ruleeval.RuleInput, n)
			for i := range inputs {
				inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1))
				inputs[i].Rule.Body += strings.Repeat("!", pad)
			}
			for _, files := range []bool{false, true} {
				for _, emptyDetail := range []bool{false, true} {
					t.Run(fmt.Sprintf("rules=%d/pad=%d/%s/files=%v/emptyDetail=%v", n, pad, v, files, emptyDetail), func(t *testing.T) {
						run := func(size int) (*script, *ruleeval.BatchResponse) {
							req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: ruleeval.DetailCompliant}
							if files {
								req.Files = []ruleeval.File{{Path: "src/a.go", Content: filler(size)}}
							} else {
								req.Diff = fillerDiff("src/a.go", size)
							}
							s := verdictScript(v, 0, true)
							if emptyDetail {
								s = emptyFirstDetail(s)
							}
							p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: n, Concurrency: 1}, s)
							resp, err := p.EvaluateBatch(context.Background(), req)
							if err != nil {
								t.Fatal(err)
							}
							return s, resp
						}
						// The largest fill sent in one verdict request, whole.
						size := largest(func(size int) bool {
							s, _ := run(size)
							return len(asked(s, "verdicts", 2)) == 1
						})
						// Both the largest fill and the one before it, which
						// rounds the other way.
						for _, size := range []int{size, size - 1} {
							s, resp := run(size)
							if len(resp.Errors) != 0 {
								t.Errorf("size %d: errors %v", size, resp.Errors)
							}
							if len(asked(s, "verdicts", 4)) != 1 {
								t.Errorf("size %d: the verdict request was not asked again", size)
							}
							if emptyDetail && len(asked(s, "detail", 4)) != 1 {
								t.Errorf("size %d: the empty detail was not asked again", size)
							}
							checkFits(t, s, maxInput)
						}
					})
				}
			}
		}
	}
}

// A part of an audit in parts that fills its extraction request to the
// last byte its budget leaves still fits, the framing counted: the tags of
// its files block and the newlines that join the blocks of a request are
// counted with the rest (strspc-manager-vho8). The first part shows
// src/a.go alone, whole, and the larger src/b.go follows in parts of its
// own. Rule bodies of both parities have the estimates round both ways.
func TestEvaluateBatch_FilledPartFits(t *testing.T) {
	const maxInput = 8000
	big := filler(4 * maxInput)
	for pad := range 2 {
		in := rule("CMD-001")
		in.Rule.Body += strings.Repeat("!", pad)
		t.Run(fmt.Sprintf("pad=%d", pad), func(t *testing.T) {
			run := func(size int) *script {
				s := budgetScript(0, false)
				p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
				files := []ruleeval.File{{Path: "src/a.go", Content: filler(size)}, {Path: "src/b.go", Content: big}}
				if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Files: files, Detail: ruleeval.DetailViolated}); err != nil {
					t.Fatal(err)
				}
				return s
			}
			// The largest src/a.go one part shows.
			size := largest(func(size int) bool {
				n := 0
				for _, r := range asked(run(size), "findings", 2) {
					if strings.Contains(r.Messages[1].Content, `path="src/a.go"`) {
						n++
					}
				}
				return n == 1
			})
			for _, size := range []int{size, size - 1} {
				checkFits(t, run(size), maxInput)
			}
		})
	}
}

// asked returns the requests s received under schema with the given
// number of messages: 2 for a first ask, 4 for a re-ask.
func asked(s *script, schema string, messages int) []Request {
	var out []Request
	for _, r := range s.reqs {
		if r.SchemaName == schema && len(r.Messages) == messages {
			out = append(out, r)
		}
	}
	return out
}

// emptyFirstDetail has s answer its first detail request with a detail
// that says neither why nor how surely, nor where (strspc-manager#338),
// under the longest verdict, as long a reply as the budget leaves room for.
func emptyFirstDetail(s *script) *script {
	var once sync.Once
	reply := s.reply
	s.reply = func(req Request, call int) (*Reply, error) {
		empty := false
		if isDetail(req) {
			once.Do(func() { empty = true })
		}
		if empty {
			return text(`{"verdict":"not_applicable","explanation":"","confidence":0,"evidence":[]}`), nil
		}
		return reply(req, call)
	}
	return s
}

// largest returns the largest size, from 1, for which fits holds; fits
// holds for every size below one it holds for.
func largest(fits func(size int) bool) int {
	lo, hi := 1, 2
	for fits(hi) {
		lo, hi = hi, 2*hi
	}
	for hi-lo > 1 {
		if mid := (lo + hi) / 2; fits(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// filler returns about size bytes of code, in lines of up to 60 bytes.
func filler(size int) string {
	var b strings.Builder
	for b.Len() < size {
		b.WriteString(strings.Repeat("x", min(59, max(size-b.Len()-1, 0))) + "\n")
	}
	return b.String()
}

// fillerDiff returns a one-file diff that adds filler(size).
func fillerDiff(path string, size int) string {
	lines := strings.Split(strings.TrimSuffix(filler(size), "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n", path, path, path, path, len(lines))
	for _, l := range lines {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

// The budget leaves room to ask a verdict request again: its re-ask carries
// the reply, a verdict for each rule, and names every rule it left out. A
// diff that would fill the budget without that room is split, so that a
// reply that leaves a rule out is asked again, and the re-ask fits.
func TestEvaluateBatch_BudgetLeavesRoomForAReask(t *testing.T) {
	const maxInput = 30000
	inputs := make([]ruleeval.RuleInput, 40)
	for i := range inputs {
		inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1))
	}
	s := budgetScript(0, true)
	p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: len(inputs), Concurrency: 1}, s)
	m := modeFor(ruleeval.BatchRequest{})
	groups, _, budget, _ := p.planRules(m.system, prompt.VerdictSchema, m.detailTokens, reasks{}, inputs)
	if len(groups) != 1 {
		t.Fatalf("%d groups, want one", len(groups))
	}
	// Two files that fill the budget left without the room for a re-ask:
	// the reply and the re-ask then split them.
	var diff string
	for n := 1; ; n++ {
		d := lineDiff("src/a.go", n) + lineDiff("src/b.go", n)
		if plan.EstimateTokens(prompt.DiffBlock(d)) > budget {
			break
		}
		diff = d
	}
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Diff: diff, Detail: ruleeval.DetailViolated})
	if err != nil || len(resp.Errors) != 0 {
		t.Fatalf("err = %v, errors = %v", err, resp.Errors)
	}
	reasked := false
	for _, r := range s.reqs {
		reasked = reasked || (r.SchemaName == "verdicts" && len(r.Messages) == 4)
	}
	if !reasked {
		t.Error("the verdict request was not asked again")
	}
	checkFits(t, s, maxInput)
}

// The Rule a diff edits goes with the diff, as context, in the verdict
// request and the detail request, through Evaluate as through
// EvaluateBatch, and never in the rules block (NTE-023).
func TestEditedRules_SentWithTheDiff(t *testing.T) {
	ruleDiff := "diff --git a/rules/ABC.json b/rules/ABC.json\n--- a/rules/ABC.json\n+++ b/rules/ABC.json\n@@ -5,1 +5,1 @@\n-      \"content\": \"old\",\n+      \"content\": \"new\",\n"
	edited := []ruleeval.EditedRule{{Path: "rules/ABC.json", EntityID: "ABC",
		Rule:  entity.Rule{ID: "ABC-001", State: "I", Body: "Every package MUST run the race detector."},
		Notes: []entity.Note{{ID: "ABC-001/01", RuleRef: "ABC-001", Type: "clarification", Content: "new"}}}}
	want := prompt.DiffBlock(ruleDiff) + prompt.EditedRulesBlock(edited)
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("violated", "The Note narrows the Rule.", 0.9)), nil
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	p := newProvider(s)
	in := rule("CMD-001")
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Diff: ruleDiff, Edited: edited}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Evaluate(context.Background(), ruleeval.EvalRequest{Rule: in.Rule, EntityID: in.EntityID, Diff: ruleDiff, Edited: edited}); err != nil {
		t.Fatal(err)
	}
	if len(s.reqs) != 4 {
		t.Fatalf("want a verdict and a detail request per call, got %d", len(s.reqs))
	}
	for i, req := range s.reqs {
		user := req.Messages[1].Content
		if !strings.HasPrefix(user, want) {
			t.Errorf("request %d does not open with the diff and its edited rule:\n%s", i, user)
		}
		if rules := user[len(want):]; strings.Contains(rules, "ABC-001") {
			t.Errorf("request %d names the edited rule outside its block:\n%s", i, user)
		}
	}
}

// errFlagged is the error of a transport whose server refused one request's
// input, such as a moderation flag.
var errFlagged = Rejected(errors.New("input flagged"))

func TestEvaluateBatch_RejectedRequestFailsItsRulesOnly(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if strings.Contains(req.Messages[1].Content, "CMD-002") {
			return nil, errFlagged
		}
		return text(verdicts("CMD-001", "compliant")), nil
	}}
	p := New(Config{Name: "test", Model: "m", MaxInputTokens: 100000, MaxRulesPerRequest: 1, Concurrency: 1}, s)
	resp, err := batch(t, p, ruleeval.DetailViolated, rule("CMD-001"), rule("CMD-002"))
	if err != nil {
		t.Fatalf("a rejected request must not abort the batch: %v", err)
	}
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant {
		t.Errorf("CMD-001 = %+v, want its verdict kept", v)
	}
	if v, ok := resp.Verdicts["CMD-002"]; ok {
		t.Errorf("CMD-002 = %+v, want no verdict", v)
	}
	var found bool
	for _, e := range resp.Errors {
		if errors.Is(e, ErrRequestRejected) && strings.Contains(e.Error(), "CMD-002") {
			found = true
		}
	}
	if !found {
		t.Errorf("errors = %v, want the rejection naming CMD-002", resp.Errors)
	}
}

// A rule judged on a split diff gets no verdict when one part's request is
// rejected: that part was never judged, so the other parts' compliance
// does not stand.
func TestEvaluateBatch_RejectedPartDropsTheVerdict(t *testing.T) {
	var b strings.Builder
	for i := range 4 {
		fmt.Fprintf(&b, "diff --git a/f%d.go b/f%d.go\n--- a/f%d.go\n+++ b/f%d.go\n@@ -0,0 +1,1 @@\n+%s\n", i, i, i, i, strings.Repeat("y", 3000))
	}
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if strings.Contains(req.Messages[1].Content, "f2.go\n---") {
			return nil, errFlagged
		}
		return text(verdicts("CMD-001", "compliant")), nil
	}}
	p := New(Config{Name: "test", Model: "m", MaxInputTokens: 6400, MaxRulesPerRequest: 40, Concurrency: 1}, s)
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Inputs: []ruleeval.RuleInput{rule("CMD-001")}, Diff: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := resp.Verdicts["CMD-001"]; ok {
		t.Errorf("CMD-001 = %+v, want no verdict", v)
	}
	if len(resp.Errors) == 0 || !errors.Is(resp.Errors[0], ErrRequestRejected) {
		t.Errorf("errors = %v", resp.Errors)
	}
}

// Any other request failure still aborts the batch.
func TestEvaluateBatch_OtherFailureAborts(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) { return nil, errors.New("connection reset") }}
	if _, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001")); err == nil {
		t.Fatal("want the batch to fail")
	}
}

// A rejected detail request is a failed detail like any other: the verdict
// it was asked to explain stands, so a violation is not lost to a warning.
func TestEvaluateBatch_RejectedDetailKeepsTheVerdict(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return nil, errFlagged
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	resp, err := batch(t, newProvider(s), ruleeval.DetailViolated, rule("CMD-001"))
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated {
		t.Errorf("CMD-001 = %+v, want the violation kept", v)
	}
	if len(resp.Errors) != 1 || !errors.Is(resp.Errors[0], ErrRequestRejected) {
		t.Errorf("errors = %v", resp.Errors)
	}
}
