package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/audit"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

var _ ruleeval.Auditor = (*Provider)(nil)

var smallFiles = []ruleeval.File{
	{Path: "src/cmd/lint.go", Content: "package cmd\n\nfunc lint() {}\n"},
	{Path: "src/cmd/sync.go", Content: "package cmd\n\nfunc sync() {}\n"},
}

// bigFiles do not fit one request together, so they are audited in parts.
var bigFiles = []ruleeval.File{
	{Path: "src/a.go", Content: strings.Repeat("x := 1\n", 15000)},
	{Path: "src/b.go", Content: strings.Repeat("y := 2\n", 15000)},
}

func runAudit(t *testing.T, p *Provider, level ruleeval.Detail, files []ruleeval.File, store ruleeval.BlobStore, inputs ...ruleeval.RuleInput) *ruleeval.BatchResponse {
	t.Helper()
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Files: files, Detail: level, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func judgement(ids []string, v string) string {
	m := map[string]any{}
	for _, id := range ids {
		m[id] = map[string]any{"verdict": v, "explanation": "Judged on the findings.", "confidence": 0.8,
			"evidence": []map[string]any{{"file": "src/a.go", "line": 1, "excerpt": "x := 1"}}}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// requiredIDs returns the rule ids a request's schema asks for.
func requiredIDs(req Request) []string {
	ids, _ := req.Schema["required"].([]string)
	return ids
}

// A file set that fits one request is judged like a diff, under the audit
// prompt, and a violation is detailed with the audit's detail schema.
func TestAudit_OneRequest(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("violated", "lint has no Long description.", 0.9)), nil
		}
		return text(verdicts("CMD-001", "violated")), nil
	}}
	resp := runAudit(t, newProvider(s), ruleeval.DetailViolated, smallFiles, nil, rule("CMD-001"))
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation == "" {
		t.Fatalf("verdict = %+v, errors %v", v, resp.Errors)
	}
	if len(s.reqs) != 2 {
		t.Fatalf("%d requests, want a verdict and a detail", len(s.reqs))
	}
	for _, req := range s.reqs {
		if req.Messages[0].Content != prompt.AuditSystem() {
			t.Errorf("%s request not under the audit prompt", req.SchemaName)
		}
		if !strings.Contains(req.Messages[1].Content, "src/cmd/sync.go") {
			t.Errorf("%s request lacks the files", req.SchemaName)
		}
	}
	if schemaJSON(s.reqs[1].Schema) != schemaJSON(prompt.AuditDetailSchema()) ||
		!strings.Contains(s.reqs[1].Messages[1].Content, prompt.AuditDetailInstruction("CMD-001", ruleeval.Violated)) {
		t.Error("the detail request is not the audit's")
	}
}

// With DetailCompliant, as rule verify and promote ask, a compliant rule
// is explained too.
func TestAudit_DetailCompliant(t *testing.T) {
	s := &script{reply: func(req Request, _ int) (*Reply, error) {
		if isDetail(req) {
			return text(detail("compliant", "Both commands are documented.", 0.8)), nil
		}
		return text(verdicts("CMD-001", "compliant")), nil
	}}
	resp := runAudit(t, newProvider(s), ruleeval.DetailCompliant, smallFiles, nil, rule("CMD-001"))
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant || v.Explanation == "" || len(v.Evidence) == 0 {
		t.Fatalf("verdict = %+v", v)
	}
}

// partsScript answers an audit in parts: findings, then a judgement.
func partsScript(v string) *script {
	return &script{reply: func(req Request, _ int) (*Reply, error) {
		ids := requiredIDs(req)
		switch req.Messages[0].Content {
		case prompt.AuditExtractSystem():
			m := map[string][]prompt.Finding{}
			for _, id := range ids {
				m[id] = []prompt.Finding{}
			}
			b, _ := json.Marshal(m)
			return text(string(b)), nil
		case prompt.AuditJudgeSystem():
			return text(judgement(ids, v)), nil
		}
		return text(verdicts("CMD-001", "compliant")), nil
	}}
}

// A file set too large for one request is audited in parts: each part
// collects findings, then one request judges the rule.
func TestAudit_InParts(t *testing.T) {
	s := partsScript("violated")
	resp := runAudit(t, newProvider(s), ruleeval.DetailViolated, bigFiles, nil, rule("CMD-001"))
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation == "" {
		t.Fatalf("verdict = %+v, errors %v", v, resp.Errors)
	}
	var extracts, judges int
	for _, req := range s.reqs {
		switch req.Messages[0].Content {
		case prompt.AuditExtractSystem():
			extracts++
		case prompt.AuditJudgeSystem():
			judges++
		}
		if !strings.Contains(req.Messages[len(req.Messages)-1].Content, "JSON Schema") {
			t.Error("an audit request lacks the JSON instruction")
		}
	}
	if extracts < 2 || judges != 1 {
		t.Errorf("%d extractions and %d judgements, want 2 or more and 1", extracts, judges)
	}
}

// A model that wraps its JSON in a code fence is read in an audit in parts as
// in a diff, at the first answer, for the findings and for the judgement.
func TestAudit_InPartsFencedReplies(t *testing.T) {
	s := partsScript("violated")
	plain := s.reply
	s.reply = func(req Request, call int) (*Reply, error) {
		r, err := plain(req, call)
		if r != nil {
			r.Text = "```json\n" + r.Text + "\n```"
		}
		return r, err
	}
	resp := runAudit(t, newProvider(s), ruleeval.DetailViolated, bigFiles, nil, rule("CMD-001"))
	if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Violated {
		t.Fatalf("verdict = %+v, errors %v", v, resp.Errors)
	}
	var extracts, judges int
	for _, req := range s.reqs {
		switch req.Messages[0].Content {
		case prompt.AuditExtractSystem():
			extracts++
		case prompt.AuditJudgeSystem():
			judges++
		}
		if len(req.Messages) > 2 {
			t.Errorf("a fenced reply was asked again: %d messages", len(req.Messages))
		}
	}
	if extracts < 2 || judges != 1 {
		t.Errorf("%d extractions and %d judgements, want 2 or more and 1", extracts, judges)
	}
}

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

// A rerun with a store reads no file and judges no rule again; what it
// keeps is under the provider's name.
func TestAudit_StoreRerun(t *testing.T) {
	store := &memStore{m: map[string][]byte{}}
	p := newProvider(partsScript("compliant"))
	runAudit(t, p, ruleeval.DetailViolated, bigFiles, store, rule("CMD-001"))
	for k := range store.m {
		if !strings.HasPrefix(k, "test/audit/") {
			t.Errorf("key %q is not under the provider's name", k)
		}
	}
	s := partsScript("compliant")
	p = newProvider(s)
	resp := runAudit(t, p, ruleeval.DetailViolated, bigFiles, store, rule("CMD-001"))
	if len(s.reqs) != 0 || resp.Verdicts["CMD-001"] == nil {
		t.Errorf("rerun sent %d requests, verdict %+v", len(s.reqs), resp.Verdicts["CMD-001"])
	}
}

// An audit of no files sends nothing.
func TestAudit_NoFiles(t *testing.T) {
	s := &script{reply: func(Request, int) (*Reply, error) { return text(verdicts("CMD-001", "compliant")), nil }}
	resp := runAudit(t, newProvider(s), ruleeval.DetailViolated, []ruleeval.File{}, nil, rule("CMD-001"))
	if len(resp.Verdicts) != 0 || len(s.reqs) != 0 {
		t.Errorf("verdicts %v after %d requests, want none", resp.Verdicts, len(s.reqs))
	}
}

func TestAuditPromptVersion(t *testing.T) {
	p := newProvider(&script{})
	if got, want := p.AuditPromptVersion(), "audit-"+prompt.AuditVersion+"+"+p.PromptVersion(); got != want {
		t.Errorf("AuditPromptVersion = %q, want %q", got, want)
	}
}

// A file set that fits the verdict request but not the detail request,
// whose schema and instruction are larger, is audited in parts rather than
// sent whole and overflowing at the detail step.
func TestAudit_BudgetCountsDetailRequest(t *testing.T) {
	in := rule("CMD-001")
	p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: 20000, MaxRulesPerRequest: 40, Concurrency: 1}, &script{})
	available := p.cfg.MaxInputTokens - plan.EstimateTokens(prompt.AuditSystem()) - requestOverheadTokens - joinTokens
	rules := plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in}))
	verdictFit := available - rules - 2*schemaTokens(prompt.VerdictSchema([]string{in.Rule.ID}))
	detailFit := available - rules - plan.EstimateTokens(prompt.AuditDetailInstruction(in.Rule.ID, ruleeval.Violated)) - 2*schemaTokens(prompt.AuditDetailSchema())
	if detailFit >= verdictFit {
		t.Fatalf("the detail request is not the larger: %d >= %d", detailFit, verdictFit)
	}
	// A file whose rendering falls between the two budgets.
	target := plan.BytesForTokens((detailFit + verdictFit) / 2)
	var b strings.Builder
	f := ruleeval.File{Path: "src/a.go"}
	for {
		b.WriteString("x := 1\n")
		lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
		if len(prompt.FileSlice(f.Path, 1, len(lines), lines)) >= target {
			break
		}
	}
	f.Content = b.String()

	s := partsScript("violated")
	p.transport = s
	runAudit(t, p, ruleeval.DetailViolated, []ruleeval.File{f}, nil, in)
	if len(s.reqs) == 0 || s.reqs[0].Messages[0].Content != prompt.AuditExtractSystem() {
		t.Errorf("the file set was sent whole, though its detail request would not fit")
	}
}

// A judgement request of an audit in parts carries its schema twice, as
// response_format and in the JSON instruction, so the judge plan counts it
// twice (strspc-manager-8iyk): rules that would fit one judgement with the
// schema counted once are judged in groups that each fit MaxInputTokens.
func TestAudit_JudgePlanCountsTheSchemaTwice(t *testing.T) {
	const n = 10
	inputs := make([]ruleeval.RuleInput, n)
	for i := range inputs {
		inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1))
	}
	files := []ruleeval.File{
		{Path: "src/a.go", Content: strings.Repeat("x := 1\n", 2000)},
		{Path: "src/b.go", Content: strings.Repeat("y := 2\n", 2000)},
	}
	scope := prompt.AuditScope(audit.FilePaths(files), 0, nil) + prompt.FindingsBlock(nil, nil)
	once := 0
	for _, in := range inputs {
		once += plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in})) +
			plan.EstimateTokens(prompt.RuleFindings(in.Rule.ID, nil)) +
			schemaTokens(prompt.JudgeSchema([]string{in.Rule.ID}))
	}
	schema := schemaTokens(prompt.JudgeSchema([]string{inputs[0].Rule.ID}))
	// Room for every rule with its schema once and half again: one
	// judgement if the schema counted once, more if it counts twice.
	maxInput := plan.EstimateTokens(prompt.AuditJudgeSystem()) + requestOverheadTokens + joinTokens + plan.EstimateTokens(scope) + once + n*schema/2

	s := partsScript("compliant")
	p := New(Config{Name: "test", Model: "m", Identity: "/effort=low", MaxInputTokens: maxInput, MaxRulesPerRequest: 40, Concurrency: 1}, s)
	resp := runAudit(t, p, ruleeval.DetailViolated, files, nil, inputs...)
	for _, in := range inputs {
		if v := resp.Verdicts[in.Rule.ID]; v == nil || v.Verdict != ruleeval.Compliant {
			t.Errorf("rule %s: verdict %+v, errors %v", in.Rule.ID, v, resp.Errors)
		}
	}
	judges := 0
	for _, req := range s.reqs {
		if req.Messages[0].Content != prompt.AuditJudgeSystem() {
			continue
		}
		judges++
		// The schema is sent as response_format; the last user turn quotes it.
		sent := schemaTokens(req.Schema)
		for _, m := range req.Messages {
			sent += plan.EstimateTokens(m.Content)
		}
		if sent > maxInput {
			t.Errorf("a judgement of %d rules costs ~%d tokens, over MaxInputTokens %d", len(requiredIDs(req)), sent, maxInput)
		}
	}
	if judges < 2 {
		t.Errorf("%d judgements, want the rules split by their schema counted twice", judges)
	}
}
