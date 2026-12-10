//go:build bench

package claude_test

// TestJevBench measures Jev triage (src/ruleeval/triage) on TestBench's
// cases, calling the real Jev API and never Claude:
//
//   - labelled: each case is asked with all the D, P and I rules of its
//     rule's entity, as `check` sends them (inheritance aside, as in
//     TestBench's ruleInputs), and only the labelled rule is
//     graded. A violated run that triage clears is a false clear: Claude
//     never sees the rule, and the violation passes CI.
//   - prs: the diffs of the latest commits of this branch, one request per
//     entity. They have no labels: the share of rules cleared is the share
//     of Claude's work triage saves.
//
// Each request goes through triage.Provider with a threshold of 0, which
// clears nothing, and Jev's answers are recorded. The thresholds are then
// swept offline by replaying the answers through triage.Provider, so the
// clear rule graded is production's and one call serves every threshold.
//
// Run from the repository root:
//
//	STRSPC_BENCH_DRY=1 go test -tags bench ./src/ruleeval/claude/ -run 'TestJevBench$' -v   # no API call
//	go test -tags bench ./src/ruleeval/claude/ -run 'TestJevBench$' -v -timeout 1h          # needs JEV_API_KEY
//
// The Jev benchmark workflow (.github/workflows/jev-bench.yml) runs it with
// the organization's key, on demand.
//
// Environment:
//
//	STRSPC_BENCH_DRY             1: list the calls and estimate the input, call nothing
//	STRSPC_BENCH_OUT             output directory (default: a new one under the temp dir)
//	STRSPC_BENCH_SETS            labelled, prs or both (default both)
//	STRSPC_BENCH_PRS             commits in the prs set (default 8, 0 to skip it)
//	STRSPC_BENCH_WORKERS         concurrent calls (default 4)
//	STRSPC_JEV_BENCH_REPS        runs of each labelled case (default 5): Jev is stochastic
//	STRSPC_JEV_BENCH_THRESHOLDS  comma-separated thresholds to sweep (default 0.01,0.02,0.05,0.1,0.2)
//
// It writes jev-results.jsonl (one row per call) and jev-report.md.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/triage"
)

// jevInputUSDPerMTok is Jev's price per million input tokens. Its output, a
// few tokens per question, is not priced here.
const jevInputUSDPerMTok = 0.042

// jevRow is one call to Jev. Error marks a call that gave nothing to grade;
// Warnings are partial failures, such as a rule Jev did not answer.
type jevRow struct {
	// Set is labelled or prs.
	Set string `json:"set"`
	// Case is the labelled case's ID, or the commit's full SHA.
	Case string `json:"case"`
	// Title is the commit's abbreviated SHA and subject, for prs.
	Title string `json:"title,omitempty"`
	// Rep numbers the runs of a labelled case from 0.
	Rep int `json:"rep"`
	// Entity is the entity whose rules were asked.
	Entity string `json:"entity,omitempty"`
	// Rule and Label are the graded rule and its label, for labelled.
	Rule  string           `json:"rule,omitempty"`
	Label ruleeval.Verdict `json:"label,omitempty"`
	// Model is the Jev model that answered.
	Model string `json:"model,omitempty"`
	// Answers are Jev's answers by rule ID.
	Answers map[string]jev.Answer `json:"answers,omitempty"`
	// InputTokens, OutputTokens and Seconds are the call's usage and time.
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Seconds      float64 `json:"seconds"`
	// Error is why the call gave nothing to grade.
	Error string `json:"error,omitempty"`
	// Warnings are partial failures, such as a rule Jev did not answer.
	Warnings []string `json:"warnings,omitempty"`
}

type jevJob struct {
	set, id, title string
	rep            int
	entity         string
	rule           string
	label          ruleeval.Verdict
	diff           string
	inputs         []ruleeval.RuleInput
}

// recorder is the Fast that triage asks during a run: the real client, with
// its last response kept.
type recorder struct {
	*jev.Client
	resp *jev.Response
}

// Ask asks the real client and keeps its response.
func (r *recorder) Ask(ctx context.Context, state any, qs map[string]jev.Question) (*jev.Response, error) {
	resp, err := r.Client.Ask(ctx, state, qs)
	r.resp = resp
	return resp, err
}

// jevReplay is the Fast of the sweep: it answers with recorded answers.
type jevReplay map[string]jev.Answer

// Ask returns the recorded answers, whatever the questions.
func (r jevReplay) Ask(context.Context, any, map[string]jev.Question) (*jev.Response, error) {
	return &jev.Response{Model: jev.DefaultModel, Answers: r}, nil
}

// Model names the Jev model the answers came from.
func (jevReplay) Model() string { return jev.DefaultModel }

// Usage is zero: a replay calls nothing.
func (jevReplay) Usage() ruleeval.Usage { return ruleeval.Usage{} }

// keepAll is the Full behind triage: it records the rules triage sends on and
// judges them compliant, so that no probe runs.
type keepAll struct{ sent []string }

// Evaluate is not used: triage sends batches.
func (*keepAll) Evaluate(context.Context, ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	return nil, errors.New("keepAll: Evaluate is not used")
}

// EvaluateBatch records the rules triage sends on and judges them compliant.
func (k *keepAll) EvaluateBatch(_ context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	out := &ruleeval.BatchResponse{Verdicts: make(map[string]*ruleeval.EvalResponse, len(req.Inputs))}
	for _, in := range req.Inputs {
		k.sent = append(k.sent, in.Rule.ID)
		out.Verdicts[in.Rule.ID] = &ruleeval.EvalResponse{Verdict: ruleeval.Compliant}
	}
	return out, nil
}

// Model names the stub.
func (*keepAll) Model() string { return "keep-all" }

// PromptVersion names the stub.
func (*keepAll) PromptVersion() string { return "keep-all" }

func TestJevBench(t *testing.T) {
	dry := os.Getenv("STRSPC_BENCH_DRY") == "1"
	if !dry && os.Getenv(jev.EnvAPIKey) == "" && os.Getenv(jev.EnvAPIKeyFallback) == "" {
		t.Skipf("%s and %s not set (STRSPC_BENCH_DRY=1 runs without them)", jev.EnvAPIKey, jev.EnvAPIKeyFallback)
	}
	root := repoRoot(t)
	var thresholds []float64
	for _, s := range strings.Split(env("STRSPC_JEV_BENCH_THRESHOLDS", "0.01,0.02,0.05,0.1,0.2"), ",") {
		th, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(th) || th < 0 || th >= 1 {
			t.Fatalf("STRSPC_JEV_BENCH_THRESHOLDS: %q is not a threshold in [0, 1)", s)
		}
		thresholds = append(thresholds, th)
	}
	reps, prs, workers := envInt(t, "STRSPC_JEV_BENCH_REPS", 5), envInt(t, "STRSPC_BENCH_PRS", 8), max(1, envInt(t, "STRSPC_BENCH_WORKERS", 4))
	sets := env("STRSPC_BENCH_SETS", "both")
	if sets != "both" && sets != "labelled" && sets != "prs" {
		t.Fatalf("STRSPC_BENCH_SETS: want labelled, prs or both, got %q", sets)
	}
	out := os.Getenv("STRSPC_BENCH_OUT")
	if out == "" {
		out = filepath.Join(os.TempDir(), "strspc-jev-bench-"+time.Now().Format("20060102-150405"))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	inputs, coreSource := ruleInputs(ctx, t, root)
	byEntity := make(map[string][]ruleeval.RuleInput)
	var entities []string
	entityOf := make(map[string]string)
	for _, in := range inputs {
		if _, ok := byEntity[in.EntityID]; !ok {
			entities = append(entities, in.EntityID)
		}
		byEntity[in.EntityID] = append(byEntity[in.EntityID], in)
		entityOf[in.Rule.ID] = in.EntityID
	}

	var jobs []jevJob
	if sets == "both" || sets == "labelled" {
		for _, c := range labelledCases {
			ent, ok := entityOf[c.Rule]
			if !ok {
				t.Fatalf("case %s: rule %s is not a D, P or I rule of the sources", c.ID, c.Rule)
			}
			for rep := range reps {
				jobs = append(jobs, jevJob{set: "labelled", id: c.ID, rep: rep, entity: ent, rule: c.Rule, label: c.Label, diff: c.Diff, inputs: byEntity[ent]})
			}
		}
	}
	if (sets == "both" || sets == "prs") && prs > 0 {
		for _, c := range recentCommits(t, root, prs) {
			for _, e := range entities {
				jobs = append(jobs, jevJob{set: "prs", id: c.sha, title: c.title, entity: e, diff: c.diff, inputs: byEntity[e]})
			}
		}
	}
	t.Logf("sources: %s and ./rules/: %d rules in %d entities; %d calls; output in %s", coreSource, len(inputs), len(entities), len(jobs), out)
	if dry {
		var bytes int
		for _, j := range jobs {
			bytes += len(j.diff)
			for _, in := range j.inputs {
				// The rule block, plus the question's fixed instructions and criteria.
				bytes += len(in.Rule.Body) + 600
				for _, n := range in.Notes {
					bytes += len(n.Content) + 40
				}
			}
		}
		tok := bytes / jev.BytesPerToken
		t.Logf("~%d input tokens, ~$%.4f", tok, float64(tok)*jevInputUSDPerMTok/1e6)
		return
	}

	f, err := os.Create(filepath.Join(out, "jev-results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var (
		mu   sync.Mutex
		rows []jevRow
		wg   sync.WaitGroup
		sem  = make(chan struct{}, workers)
	)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r := jevRun(ctx, j)
			line, err := json.Marshal(r)
			mu.Lock()
			defer mu.Unlock()
			rows = append(rows, r)
			if err == nil {
				_, err = f.Write(append(line, '\n'))
			}
			if err != nil {
				t.Errorf("writing %s/%s: %v", j.set, j.id, err)
			}
		}()
	}
	wg.Wait()

	report := writeJevReport(rows, thresholds)
	if err := os.WriteFile(filepath.Join(out, "jev-report.md"), []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + report)
	failed := 0
	for _, r := range rows {
		if r.Error != "" {
			failed++
		}
	}
	if len(rows) > 0 && failed == len(rows) {
		t.Errorf("all %d calls failed; first: %s", failed, rows[0].Error)
	}
}

// jevRun asks Jev about j's rules through triage, which clears nothing at a
// threshold of 0, and records the answers.
func jevRun(ctx context.Context, j jevJob) jevRow {
	r := jevRow{Set: j.set, Case: j.id, Title: j.title, Rep: j.rep, Entity: j.entity, Rule: j.rule, Label: j.label}
	c, err := jev.New(jev.Config{})
	if err != nil {
		r.Error = err.Error()
		return r
	}
	rec := &recorder{Client: c}
	zero := 0.0
	p, err := triage.New(rec, &keepAll{}, triage.Config{Threshold: &zero})
	if err != nil {
		r.Error = err.Error()
		return r
	}
	start := time.Now()
	resp, err := p.EvaluateBatch(ctx, ruleeval.BatchRequest{EntityID: j.entity, Inputs: j.inputs, Diff: j.diff})
	r.Seconds = time.Since(start).Seconds()
	u := c.Usage()
	r.InputTokens, r.OutputTokens = u.InputTokens, u.OutputTokens
	if err != nil {
		r.Error = err.Error()
		return r
	}
	for _, e := range resp.Errors {
		r.Warnings = append(r.Warnings, e.Error())
	}
	if rec.resp != nil {
		r.Model, r.Answers = rec.resp.Model, rec.resp.Answers
	}
	if j.set == "labelled" {
		if _, ok := r.Answers[j.rule]; !ok {
			r.Error = "Jev gave no answer for " + j.rule
		}
	}
	return r
}

// clearedAt returns the rules triage clears at threshold th given answers,
// replaying them through triage.Provider.
func clearedAt(answers map[string]jev.Answer, th float64) (map[string]bool, error) {
	inputs := make([]ruleeval.RuleInput, 0, len(answers))
	for id := range answers {
		inputs = append(inputs, ruleeval.RuleInput{Rule: entity.Rule{ID: id}})
	}
	full := &keepAll{}
	p, err := triage.New(jevReplay(answers), full, triage.Config{Threshold: &th})
	if err != nil {
		return nil, err
	}
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Inputs: inputs})
	if err != nil {
		return nil, err
	}
	cleared := make(map[string]bool, len(resp.Verdicts))
	for id := range resp.Verdicts {
		cleared[id] = true
	}
	for _, id := range full.sent {
		delete(cleared, id)
	}
	return cleared, nil
}

// jevCounts tallies the runs that gave an answer at one threshold.
type jevCounts struct {
	// FalseClears and Violated count the labelled violated runs: cleared, all.
	FalseClears, Violated int
	// Cleared and NonViolated count the labelled compliant and
	// not_applicable runs: cleared, all.
	Cleared, NonViolated int
	// PRCleared and PRAsked count the rules on recent commits: cleared, answered.
	PRCleared, PRAsked int
}

func jevTally(rows []jevRow, th float64) (jevCounts, error) {
	var c jevCounts
	for _, r := range rows {
		if r.Error != "" {
			continue
		}
		switch r.Set {
		case "labelled":
			a, ok := r.Answers[r.Rule]
			if !ok {
				continue
			}
			cl, err := clearedAt(map[string]jev.Answer{r.Rule: a}, th)
			if err != nil {
				return c, err
			}
			if r.Label == ruleeval.Violated {
				c.Violated++
				if cl[r.Rule] {
					c.FalseClears++
				}
			} else {
				c.NonViolated++
				if cl[r.Rule] {
					c.Cleared++
				}
			}
		case "prs":
			cl, err := clearedAt(r.Answers, th)
			if err != nil {
				return c, err
			}
			c.PRAsked += len(r.Answers)
			c.PRCleared += len(cl)
		}
	}
	return c, nil
}

func share(n, of int) string {
	if of == 0 {
		return "–"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(n)/float64(of))
}

func writeJevReport(rows []jevRow, thresholds []float64) string {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b jevRow) int {
		return cmpJoin(strings.Compare(a.Set, b.Set), strings.Compare(a.Case, b.Case), a.Rep-b.Rep, strings.Compare(a.Entity, b.Entity))
	})
	var b strings.Builder
	var failed int
	var in, outTok int64
	models := map[string]bool{}
	for _, r := range rows {
		if r.Error != "" {
			failed++
		}
		in += r.InputTokens
		outTok += r.OutputTokens
		if r.Model != "" {
			models[r.Model] = true
		}
	}
	plural := "s"
	if failed == 1 {
		plural = ""
	}
	b.WriteString("# Jev triage benchmark\n\n")
	fmt.Fprintf(&b, "%d calls to %s, %d failed call%s. %d input and %d output tokens: about $%.4f at $%.3f per million input tokens.\n\n",
		len(rows), strings.Join(slices.Sorted(func(yield func(string) bool) {
			for m := range models {
				if !yield(m) {
					return
				}
			}
		}), ", "), failed, plural, in, outTok, float64(in)*jevInputUSDPerMTok/1e6, jevInputUSDPerMTok)

	b.WriteString("## Thresholds\n\nTriage clears a rule when Jev chose compliant or not_applicable and P(violated) is under the threshold. ")
	b.WriteString("A false clear is a labelled violated run that triage clears: Claude never sees the rule, and the violation passes CI. ")
	b.WriteString("Cleared non-violated runs, and cleared rules on recent commits, are work Claude no longer does.\n\n")
	b.WriteString("| threshold | false clears (violated runs cleared) | non-violated runs cleared | rules cleared on recent commits |\n|---|---|---|---|\n")
	for _, th := range thresholds {
		c, err := jevTally(rows, th)
		if err != nil {
			fmt.Fprintf(&b, "| %g | error: %v | | |\n", th, err)
			continue
		}
		fmt.Fprintf(&b, "| %g | %d of %d | %d of %d (%s) | %d of %d (%s) |\n", th, c.FalseClears, c.Violated,
			c.Cleared, c.NonViolated, share(c.Cleared, c.NonViolated), c.PRCleared, c.PRAsked, share(c.PRCleared, c.PRAsked))
	}

	b.WriteString("\n## Labelled cases\n\nJev's choice for the labelled rule in each run, in run order, and the range of P(violated) over the runs.\n\n")
	b.WriteString("| case | rule | label | Jev's choices by run | lowest P(violated) | highest P(violated) |\n|---|---|---|---|---|---|\n")
	for i := 0; i < len(rows); {
		r := rows[i]
		if r.Set != "labelled" {
			i++
			continue
		}
		var choices []string
		lo, hi := math.Inf(1), math.Inf(-1)
		for ; i < len(rows) && rows[i].Set == r.Set && rows[i].Case == r.Case; i++ {
			a, ok := rows[i].Answers[r.Rule]
			if rows[i].Error != "" || !ok {
				choices = append(choices, "error")
				continue
			}
			choices = append(choices, a.Choice)
			pv := a.Probabilities[string(ruleeval.Violated)]
			lo, hi = math.Min(lo, pv), math.Max(hi, pv)
		}
		pr := func(p float64) string {
			if math.IsInf(p, 0) {
				return "–"
			}
			return fmt.Sprintf("%.3f", p)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", r.Case, r.Rule, r.Label, strings.Join(choices, ", "), pr(lo), pr(hi))
	}

	type commitTally struct {
		title   string
		asked   int
		cleared []int
	}
	var shas []string
	commits := map[string]*commitTally{}
	for _, r := range rows {
		if r.Set != "prs" || r.Error != "" {
			continue
		}
		ct, ok := commits[r.Case]
		if !ok {
			ct = &commitTally{title: r.Title, cleared: make([]int, len(thresholds))}
			commits[r.Case] = ct
			shas = append(shas, r.Case)
		}
		ct.asked += len(r.Answers)
		for i, th := range thresholds {
			if cl, err := clearedAt(r.Answers, th); err == nil {
				ct.cleared[i] += len(cl)
			}
		}
	}
	if len(shas) > 0 {
		b.WriteString("\n## Recent commits\n\nRules cleared out of the rules Jev answered, per commit.\n\n| commit | rules answered |")
		for _, th := range thresholds {
			fmt.Fprintf(&b, " cleared at %g |", th)
		}
		b.WriteString("\n|---|---|" + strings.Repeat("---|", len(thresholds)) + "\n")
		for _, sha := range shas {
			ct := commits[sha]
			// The title starts with the abbreviated SHA (recentCommits).
			fmt.Fprintf(&b, "| %s | %d |", ct.title, ct.asked)
			for _, n := range ct.cleared {
				fmt.Fprintf(&b, " %d (%s) |", n, share(n, ct.asked))
			}
			b.WriteString("\n")
		}
	}

	var errs []string
	for _, r := range rows {
		if r.Error != "" {
			errs = append(errs, fmt.Sprintf("- %s %s run %d: %s", r.Set, r.Case, r.Rep, r.Error))
		}
		for _, w := range r.Warnings {
			errs = append(errs, fmt.Sprintf("- %s %s run %d (warning): %s", r.Set, r.Case, r.Rep, w))
		}
	}
	if len(errs) > 0 {
		b.WriteString("\n## Errors\n\n" + strings.Join(errs[:min(len(errs), 20)], "\n") + "\n")
		if len(errs) > 20 {
			fmt.Fprintf(&b, "\nand %d more in jev-results.jsonl.\n", len(errs)-20)
		}
	}
	return b.String()
}

// cmpJoin returns the first non-zero comparison.
func cmpJoin(cs ...int) int {
	for _, c := range cs {
		if c != 0 {
			return c
		}
	}
	return 0
}
