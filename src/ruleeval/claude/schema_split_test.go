package claude_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/claude"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// grammarTooLarge is the message the API returns when the output schema of
// a request compiles to a grammar over its limit (strspc-CLI#322).
const grammarTooLarge = "The compiled grammar is too large, which would cause performance issues. Simplify your tool schemas or reduce the number of strict tools."

// grammarServer answers like the Messages API but refuses, with the
// grammar-too-large 400, any request whose output schema is keyed by more
// than limit rule ids. Verdict requests are answered compliant, extractions
// with no findings and judgements compliant, so a split request is
// answered the same as a whole one. It records the rule ids of each
// request it answered or refused.
type grammarServer struct {
	limit int

	mu       sync.Mutex
	answered [][]string
	refused  [][]string
	// refusedKinds counts the refused requests by the type of their
	// per-rule values: string (verdicts), array (extraction), object
	// (judgement).
	refusedKinds map[string]int
	// bodies holds the body of every request, in order.
	bodies []string
}

func (g *grammarServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.bodies = append(g.bodies, string(body))
	g.mu.Unlock()
	var req struct {
		OutputConfig struct {
			Format struct {
				Schema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, 400, apiError(400, "invalid_request_error", err.Error()))
		return
	}
	props := req.OutputConfig.Format.Schema.Properties
	if _, ok := props["verdict"]; ok { // a detail request for one rule
		writeJSON(w, 200, message("end_turn", verdictDetailText("compliant", "Holds.", 0.9), nil))
		return
	}
	ids := make([]string, 0, len(props))
	kind := ""
	for id, raw := range props {
		ids = append(ids, id)
		var v struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &v)
		kind = v.Type
	}
	g.mu.Lock()
	if len(ids) > g.limit {
		g.refused = append(g.refused, ids)
		if g.refusedKinds == nil {
			g.refusedKinds = map[string]int{}
		}
		g.refusedKinds[kind]++
		g.mu.Unlock()
		writeJSON(w, 400, apiError(400, "invalid_request_error", grammarTooLarge))
		return
	}
	g.answered = append(g.answered, ids)
	g.mu.Unlock()
	out := map[string]any{}
	for id, raw := range props {
		var v struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &v)
		switch v.Type {
		case "string": // verdict request
			out[id] = "compliant"
		case "array": // extraction
			out[id] = []any{}
		default: // judgement
			out[id] = map[string]any{"verdict": "compliant", "explanation": "Holds.", "confidence": 0.9, "evidence": []any{}}
		}
	}
	b, _ := json.Marshal(out)
	writeJSON(w, 200, message("end_turn", string(b), nil))
}

func (g *grammarServer) provider(t *testing.T, opts ...func(*claude.Config)) *claude.Provider {
	t.Helper()
	t.Setenv(claude.EnvBaseURL, "")
	srv := httptest.NewTLSServer(g)
	t.Cleanup(srv.Close)
	cfg := claude.Config{APIKey: "k", BaseURL: srv.URL, HTTPClient: srv.Client(), MaxRetries: 1, Concurrency: 1}
	for _, o := range opts {
		o(&cfg)
	}
	p, err := claude.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func manyRules(n int) []ruleeval.RuleInput {
	ins := make([]ruleeval.RuleInput, n)
	for i := range ins {
		ins[i] = rule(fmt.Sprintf("CMD-%03d", i+1), "every command must have a test")
	}
	return ins
}

// checkAllCompliant fails unless every input got a compliant verdict and
// the batch reported no error.
func checkAllCompliant(t *testing.T, resp *ruleeval.BatchResponse, err error, inputs []ruleeval.RuleInput) {
	t.Helper()
	if err != nil {
		t.Fatalf("err = %v, want the group split until the schema fits", err)
	}
	if len(resp.Errors) != 0 {
		t.Errorf("errors = %v", resp.Errors)
	}
	for _, in := range inputs {
		if v := resp.Verdicts[in.Rule.ID]; v == nil || v.Verdict != ruleeval.Compliant {
			t.Errorf("%s = %+v, want compliant", in.Rule.ID, v)
		}
	}
}

// A diff evaluation whose verdict schema is refused as too large splits the
// group until each part is accepted.
func TestEvaluateBatch_SplitsAGroupWhoseSchemaIsTooLarge(t *testing.T) {
	g := &grammarServer{limit: 2}
	inputs := manyRules(5)
	resp, err := g.provider(t).EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Diff: diffWithLong})
	checkAllCompliant(t, resp, err, inputs)
	if len(g.refused) == 0 {
		t.Error("the server never refused a request: the test does not exercise the split")
	}
	for _, ids := range g.answered {
		if len(ids) > 2 {
			t.Errorf("a request over the limit was answered: %v", ids)
		}
	}
}

// An audit in one request splits the same way.
func TestAudit_SplitsAGroupWhoseSchemaIsTooLarge(t *testing.T) {
	g := &grammarServer{limit: 2}
	inputs := manyRules(5)
	files := []ruleeval.File{{Path: "src/cmd/lint.go", Content: commandGo("lint")}}
	resp, err := g.provider(t).EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Files: files})
	checkAllCompliant(t, resp, err, inputs)
	if len(g.refused) == 0 {
		t.Error("the server never refused a request: the test does not exercise the split")
	}
}

// An audit in parts splits both its extractions and its judgement.
func TestAuditInParts_SplitsAGroupWhoseSchemaIsTooLarge(t *testing.T) {
	g := &grammarServer{limit: 2}
	inputs := manyRules(5)
	files := []ruleeval.File{
		{Path: "src/cmd/lint.go", Content: commandGo("lint")},
		{Path: "src/cmd/sync.go", Content: commandGo("sync")},
		{Path: "src/cmd/lint_test.go", Content: commandTestGo("lint")},
	}
	p := g.provider(t, partsBudget(inputs, len(commandGo("lint"))+200))
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Files: files})
	checkAllCompliant(t, resp, err, inputs)
	if g.refusedKinds["array"] == 0 || g.refusedKinds["object"] == 0 {
		t.Errorf("refused %v, want both an extraction and a judgement refused", g.refusedKinds)
	}
}

// A single rule whose schema is still too large is reported for that rule;
// the others are evaluated and the batch does not fail.
func TestEvaluateBatch_ReportsASingleRuleWhoseSchemaIsTooLarge(t *testing.T) {
	g := &grammarServer{limit: 0}
	inputs := manyRules(2)
	resp, err := g.provider(t).EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Diff: diffWithLong})
	if err != nil {
		t.Fatalf("err = %v, want the rules reported one by one", err)
	}
	if len(resp.Verdicts) != 0 {
		t.Errorf("verdicts = %v, want none", resp.Verdicts)
	}
	for _, in := range inputs {
		found := false
		for _, e := range resp.Errors {
			if strings.Contains(e.Error(), in.Rule.ID) && errors.Is(e, claude.ErrSchemaTooLarge) {
				found = true
			}
		}
		if !found {
			t.Errorf("no ErrSchemaTooLarge error names %s: %v", in.Rule.ID, resp.Errors)
		}
	}
	for _, e := range resp.Errors {
		if errors.Is(e, ruleeval.ErrUnavailable) {
			t.Errorf("a schema too large is not the provider being unavailable: %v", e)
		}
	}
}

// The SDK's error text carries the response's workspace header, so a 400
// from a workspace-scoped key reads "(Workspace-ID: …)" whatever the API
// said. Only the API's own message decides how a 400 is classified
// (strspc-CLI#322 was reported as the provider being unavailable).
func TestEvaluateBatch_ClassifiesA400ByItsMessage(t *testing.T) {
	for _, tc := range []struct {
		name, msg   string
		unavailable bool
		tooLarge    bool
	}{
		{"grammar", grammarTooLarge, false, true},
		{"other", "messages.0.content.0.text: text content blocks must be non-empty", false, false},
		{"workspace key", "This API key is not scoped to a workspace, so this request must include the anthropic-workspace-id header.", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(claude.EnvBaseURL, "")
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("anthropic-workspace-id", "wrkspc_01synthetic")
				writeJSON(w, 400, apiError(400, "invalid_request_error", tc.msg))
			}))
			defer srv.Close()
			p, err := claude.New(claude.Config{APIKey: "k", BaseURL: srv.URL, HTTPClient: srv.Client(), MaxRetries: 1})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: manyRules(1), Diff: diffWithLong})
			got := err
			if got == nil && len(resp.Errors) > 0 {
				got = resp.Errors[0]
			}
			if got == nil || !strings.Contains(got.Error(), "Workspace-ID") {
				t.Fatalf("err = %v, want the SDK's text with the workspace header", got)
			}
			if errors.Is(got, ruleeval.ErrUnavailable) != tc.unavailable {
				t.Errorf("err = %v, unavailable = %v, want %v", got, !tc.unavailable, tc.unavailable)
			}
			if errors.Is(got, claude.ErrSchemaTooLarge) != tc.tooLarge {
				t.Errorf("err = %v, schema too large = %v, want %v", got, !tc.tooLarge, tc.tooLarge)
			}
		})
	}
}

// The verdict schema of a diff counts against its budget
// (strspc-manager-z7d): next to forty rules in one group, a diff that fits
// with their text but not with their schema as well is split. The schema of
// the whole group outweighs any one rule's detail request, so it is what
// sets the diff's budget here.
func TestEvaluateBatch_CountsTheVerdictSchemaInTheBudget(t *testing.T) {
	g := &grammarServer{limit: 1000}
	inputs := manyRules(40)
	ids := make([]string, len(inputs))
	for i, in := range inputs {
		ids[i] = in.Rule.ID
	}
	b, err := json.Marshal(prompt.VerdictSchema(ids))
	if err != nil {
		t.Fatal(err)
	}
	available := claude.DefaultMaxInputTokens - claude.EstimateTokens(prompt.System()) - 256
	withText := available - claude.EstimateTokens(prompt.RulesBlock(inputs))
	withSchema := withText - claude.EstimateTokens(string(b))
	// Two files whose diff falls between the two budgets.
	perLine := len(bigHunkDiff("src/a.go", 2)) - len(bigHunkDiff("src/a.go", 1))
	// About two bytes a token, over two files: a start the loop corrects.
	n := (withSchema + withText) / 2 / perLine
	diff := func() string { return bigHunkDiff("src/a.go", n) + bigHunkDiff("src/b.go", n) }
	for claude.EstimateTokens(prompt.DiffBlock(diff())) < (withSchema+withText)/2 {
		n++
	}
	if got := claude.EstimateTokens(prompt.DiffBlock(diff())); got <= withSchema || got > withText {
		t.Fatalf("the diff (~%d tokens) does not fall between %d and %d", got, withSchema, withText)
	}
	p := g.provider(t, func(c *claude.Config) { c.MaxRulesPerRequest = len(inputs) })
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Diff: diff()})
	checkAllCompliant(t, resp, err, inputs)
	if len(g.answered) < 2 {
		t.Errorf("answered %d verdict requests, want the diff split by the rules' schema", len(g.answered))
	}
	for _, a := range g.answered {
		if len(a) != len(inputs) {
			t.Errorf("a request asked for %d rules, want all %d in one group", len(a), len(inputs))
		}
	}
}

// detailBudgets returns, for one rule under system, the tokens left for the
// diff or files by its verdict request and by its detail request, the
// larger as claude sends them: the schema once, as the output format.
func detailBudgets(t *testing.T, maxInput int, system string, in ruleeval.RuleInput, detailSchema func() map[string]any, instruction func(string, ruleeval.Verdict) string) (verdictFit, detailFit int) {
	t.Helper()
	schema := func(s map[string]any) int {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return claude.EstimateTokens(string(b))
	}
	available := maxInput - claude.EstimateTokens(system) - 256
	rules := claude.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in}))
	verdictFit = available - rules - schema(prompt.VerdictSchema([]string{in.Rule.ID}))
	detailFit = available - rules - schema(detailSchema()) -
		max(claude.EstimateTokens(instruction(in.Rule.ID, ruleeval.Violated)), claude.EstimateTokens(instruction(in.Rule.ID, ruleeval.Compliant)))
	if detailFit >= verdictFit {
		t.Fatalf("the detail request is not the larger: %d >= %d", detailFit, verdictFit)
	}
	return verdictFit, detailFit
}

// A diff that fits the verdict request but not the detail request, whose
// schema and instruction are larger, is split rather than sent whole and
// overflowing at the detail step (strspc-manager-lggd).
func TestEvaluateBatch_BudgetCountsTheDetailRequest(t *testing.T) {
	const maxInput = 20000
	in := manyRules(1)[0]
	verdictFit, detailFit := detailBudgets(t, maxInput, prompt.System(), in, prompt.DetailSchema, prompt.DetailInstructionFor)
	// Two files whose diff falls between the two budgets.
	var diff string
	for n := 1; ; n++ {
		diff = bigHunkDiff("src/a.go", n) + bigHunkDiff("src/b.go", n)
		if claude.EstimateTokens(prompt.DiffBlock(diff)) >= (detailFit+verdictFit)/2 {
			break
		}
	}
	if claude.EstimateTokens(prompt.DiffBlock(diff)) > verdictFit {
		t.Fatalf("the diff does not fit the verdict request")
	}
	g := &grammarServer{limit: 1000}
	p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput })
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Diff: diff, Detail: ruleeval.DetailCompliant})
	checkAllCompliant(t, resp, err, []ruleeval.RuleInput{in})
	if len(g.answered) < 2 {
		t.Errorf("%d verdict requests, want the diff split so that its detail requests fit", len(g.answered))
	}
}

// A file set that fits the verdict request but not the detail request is
// audited in parts rather than sent whole (strspc-manager-lggd).
func TestAudit_BudgetCountsTheDetailRequest(t *testing.T) {
	const maxInput = 20000
	in := manyRules(1)[0]
	verdictFit, detailFit := detailBudgets(t, maxInput, prompt.AuditSystem(), in, prompt.AuditDetailSchema, prompt.AuditDetailInstruction)
	// A file whose rendering falls between the two budgets.
	f := ruleeval.File{Path: "src/a.go"}
	var b strings.Builder
	for {
		b.WriteString("x := 1\n")
		lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
		if claude.EstimateTokens(prompt.FilesBlock(prompt.FileSlice(f.Path, 1, len(lines), lines))) >= (detailFit+verdictFit)/2 {
			break
		}
	}
	f.Content = b.String()
	g := &grammarServer{limit: 1000}
	p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput })
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Files: []ruleeval.File{f}, Detail: ruleeval.DetailCompliant})
	checkAllCompliant(t, resp, err, []ruleeval.RuleInput{in})
	if len(g.bodies) == 0 || !isExtractRequest(g.bodies[0]) {
		t.Errorf("the file set was sent whole, though its detail request would not fit")
	}
}

// requestTokens estimates a recorded request body as the planner counts
// it: the system prompt, every text block and the output schema.
func requestTokens(t *testing.T, body string) int {
	t.Helper()
	var req struct {
		System   []struct{ Text string } `json:"system"`
		Messages []struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"messages"`
		OutputConfig struct {
			Format struct {
				Schema json.RawMessage `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range req.System {
		n += claude.EstimateTokens(s.Text)
	}
	for _, m := range req.Messages {
		for _, c := range m.Content {
			n += claude.EstimateTokens(c.Text)
		}
	}
	var schema any
	if err := json.Unmarshal(req.OutputConfig.Format.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	return n + claude.EstimateTokens(string(b))
}

// checkFits fails unless every request the server answered or refused
// fits maxInput, counted as the planner counts it: its text, its schema
// and the framing (requestOverheadTokens).
func checkFits(t *testing.T, g *grammarServer, maxInput int) {
	t.Helper()
	for i, body := range g.bodies {
		if n := requestTokens(t, body) + claude.RequestOverheadTokens; n > maxInput {
			t.Errorf("request %d (%s): ~%d tokens, over MaxInputTokens %d", i+1, requestKind(body), n, maxInput)
		}
	}
}

// requestKind names the kind of a recorded request, for the errors of
// checkFits.
func requestKind(body string) string {
	switch {
	case isExtractRequest(body):
		return "findings"
	case isJudgeRequest(body):
		return "judgement"
	case isDetailRequest(body):
		return "detail"
	}
	return "verdicts"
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

// noteRule returns CMD-001 with the longest rationale note that keeps the
// rule and its one-rule verdict schema within limit tokens.
func noteRule(t *testing.T, limit int) ruleeval.RuleInput {
	t.Helper()
	verdictCost := func(in ruleeval.RuleInput) int {
		b, err := json.Marshal(prompt.VerdictSchema([]string{in.Rule.ID}))
		if err != nil {
			t.Fatal(err)
		}
		return claude.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in})) + claude.EstimateTokens(string(b))
	}
	var fit ruleeval.RuleInput
	for n := 1; ; n++ {
		in := rule("CMD-001", "every command must have a test", entity.Note{ID: "CMD-001/01", RuleRef: "CMD-001", Type: "rationale", Content: strings.Repeat("why ", n)})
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
// out of the group (strspc-manager-i9wo). Forty short rules next to a
// ~5k-token diff or file set are one verdict request at 20k and at 50k
// input tokens, as in v1.73.0, and every request still fits.
func TestEvaluateBatch_GroupsRulesOnTheirVerdictCost(t *testing.T) {
	inputs := manyRules(40)
	for _, maxInput := range []int{20000, 50000} {
		for _, files := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/files=%v", maxInput, files), func(t *testing.T) {
				req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: ruleeval.DetailCompliant}
				if files {
					req.Files = []ruleeval.File{{Path: "src/a.go", Content: strings.Repeat("x := someFunctionCall(argument)\n", 300)}}
				} else {
					req.Diff = lineDiff("src/a.go", 300)
				}
				g := &grammarServer{limit: 1000}
				p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput; c.MaxRulesPerRequest = len(inputs) })
				resp, err := p.EvaluateBatch(context.Background(), req)
				checkAllCompliant(t, resp, err, inputs)
				if len(g.answered) != 1 || len(g.answered[0]) != len(inputs) {
					t.Errorf("verdict requests asked for %d groups, want all %d rules in one", len(g.answered), len(inputs))
				}
				checkFits(t, g, maxInput)
			})
		}
	}
}

// A rule whose verdict request fits its half of a request is judged, even
// when its detail request costs more than that half: the detail request
// goes out alone, and the diff keeps what it leaves (strspc-manager-i9wo).
func TestEvaluateBatch_JudgesARuleWhoseDetailRequestFits(t *testing.T) {
	const maxInput = 8000
	available := maxInput - claude.EstimateTokens(prompt.System()) - 256
	in := noteRule(t, available/2)
	_, detailFit := detailBudgets(t, maxInput, prompt.System(), in, prompt.DetailSchema, prompt.DetailInstructionFor)
	if detail := available - detailFit; detail <= available/2 || detail > available*3/4 {
		t.Fatalf("the detail request (~%d tokens) does not fall between %d and %d", detail, available/2, available*3/4)
	}
	g := &grammarServer{limit: 1000}
	p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput })
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Diff: lineDiff("src/a.go", 2), Detail: ruleeval.DetailCompliant})
	checkAllCompliant(t, resp, err, []ruleeval.RuleInput{in})
	checkFits(t, g, maxInput)
}

// A rule whose verdict request fits but whose detail request would leave
// the diff less than a quarter of a request is reported, with what its
// detail request costs, and no request is made.
func TestEvaluateBatch_RuleWhoseDetailRequestIsTooLarge(t *testing.T) {
	maxInput := claude.EstimateTokens(prompt.System()) + 256 + 1600
	available := 1600
	in := noteRule(t, available/2)
	_, detailFit := detailBudgets(t, maxInput, prompt.System(), in, prompt.DetailSchema, prompt.DetailInstructionFor)
	detail := available - detailFit
	if detail <= available*3/4 {
		t.Fatalf("the detail request (~%d tokens) fits %d", detail, available*3/4)
	}
	p, err := claude.New(claude.Config{APIKey: "k", MaxInputTokens: maxInput, HTTPClient: &http.Client{Transport: failingTransport{}}})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{EntityID: "CMD", Inputs: []ruleeval.RuleInput{in}, Diff: diffWithLong, Detail: ruleeval.DetailCompliant})
	if err != nil {
		t.Fatalf("an oversize rule must not fail the batch: %v", err)
	}
	if len(resp.Verdicts) != 0 {
		t.Errorf("no verdict expected, got %v", resp.Verdicts)
	}
	want := fmt.Sprintf("rule CMD-001 (~%d tokens in its detail request) exceeds the rules budget of ~%d tokens for a detail request", detail, available*3/4)
	if len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), want) {
		t.Fatalf("errors = %v, want one containing %q", resp.Errors, want)
	}
}

// A diff or file set that fills a request to the last byte its budget
// leaves still fits every request it is sent in, the framing counted: the
// tags of its block are counted with the rest (strspc-manager-vho8). One
// rule, detailed, makes its detail request the largest; forty rules, not
// detailed, their verdict request. Rule bodies of both parities have the
// estimates round both ways.
func TestEvaluateBatch_FilledBudgetFits(t *testing.T) {
	for _, n := range []int{1, 40} {
		maxInput, level := 8000, ruleeval.DetailCompliant
		if n > 1 {
			// Forty rules take one request at 20000 tokens.
			maxInput, level = 20000, ruleeval.DetailViolated
		}
		for pad := range 2 {
			inputs := make([]ruleeval.RuleInput, n)
			for i := range inputs {
				inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1), "every command must have a test"+strings.Repeat("!", pad))
			}
			for _, files := range []bool{false, true} {
				t.Run(fmt.Sprintf("rules=%d/pad=%d/files=%v", n, pad, files), func(t *testing.T) {
					run := func(size int) (*grammarServer, bool) {
						req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: level}
						if files {
							req.Files = []ruleeval.File{{Path: "src/a.go", Content: filler(size)}}
						} else {
							req.Diff = fillerDiff("src/a.go", size)
						}
						g := &grammarServer{limit: 1000}
						p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput; c.MaxRulesPerRequest = n })
						resp, err := p.EvaluateBatch(context.Background(), req)
						if err != nil {
							t.Fatal(err)
						}
						verdicts := 0
						for _, body := range g.bodies {
							if requestKind(body) == "verdicts" {
								verdicts++
							}
						}
						return g, len(resp.Errors) == 0 && verdicts == 1
					}
					size := largest(func(size int) bool { _, ok := run(size); return ok })
					// Both the largest fill and the one before it, which
					// rounds the other way.
					for _, size := range []int{size, size - 1} {
						g, _ := run(size)
						checkFits(t, g, maxInput)
					}
				})
			}
		}
	}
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

// Whatever the rules, notes, diff or files, no request exceeds
// MaxInputTokens, its framing counted: verdicts, details, extractions and
// judgements alike. Notes reach past the rules budget at the smaller
// limits, so rules near both refusal thresholds are planned too.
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
	for range 12 {
		maxInput := []int{6000, 8000, 15000, 30000}[rng.Intn(4)]
		n := 1 + rng.Intn(3)
		if rng.Intn(2) == 0 {
			n = 1 + rng.Intn(45)
		}
		inputs := make([]ruleeval.RuleInput, n)
		for i := range inputs {
			inputs[i] = rule(fmt.Sprintf("CMD-%03d", i+1), "every command must have a test")
			if rng.Intn(2) == 0 {
				inputs[i].Notes = []entity.Note{{ID: inputs[i].Rule.ID + "/01", RuleRef: inputs[i].Rule.ID, Type: "rationale", Content: strings.Repeat("why ", rng.Intn(1500))}}
			}
		}
		req := ruleeval.BatchRequest{EntityID: "CMD", Inputs: inputs, Detail: ruleeval.DetailCompliant}
		if rng.Intn(2) == 0 {
			for f := range 1 + rng.Intn(4) {
				req.Diff += lineDiff(fmt.Sprintf("src/f%d.go", f), rng.Intn(400))
			}
		} else {
			for f := range 1 + rng.Intn(4) {
				req.Files = append(req.Files, ruleeval.File{Path: fmt.Sprintf("src/f%d.go", f), Content: strings.Repeat("x := someFunctionCall(argument)\n", rng.Intn(1200))})
			}
		}
		g := &grammarServer{limit: 1000}
		p := g.provider(t, func(c *claude.Config) { c.MaxInputTokens = maxInput; c.MaxRulesPerRequest = 40 })
		if _, err := p.EvaluateBatch(context.Background(), req); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		checkFits(t, g, maxInput)
	}
}
