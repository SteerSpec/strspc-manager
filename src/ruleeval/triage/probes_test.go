package triage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
)

const probeDiff = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n" +
	"@@ -1,2 +1,2 @@ func A() {\n-x\n+y\n@@ -10,1 +12,2 @@ func B() {\n+z\n" +
	"diff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n@@ -3 +3 @@\n+w\n"

func choice(top string, p float64) jev.Answer {
	return jev.Answer{Type: jev.TypeChoice, Choice: top, Confidence: p, Probabilities: map[string]float64{top: p}}
}

func noul(p float64) jev.Answer { return jev.Answer{Type: jev.TypeNoul, Noul: &p} }

func violatedFast(extra map[string]jev.Answer) *fakeFast {
	return &fakeFast{probs: map[string][3]float64{"E-001": {0.1, 0.8, 0.1}}, extra: extra}
}

func withNotes(in ruleeval.RuleInput) ruleeval.RuleInput {
	in.Notes = []entity.Note{{ID: "E-001/01", Type: "example", Content: "Like this."}}
	return in
}

func TestProbes_HintsOnAViolation(t *testing.T) {
	fast := violatedFast(map[string]jev.Answer{
		"E-001:file": choice("file:a.go", 0.82),
		"E-001:kind": choice("missing", 0.64),
		"E-001:note": choice("E-001/01", 0.55),
		"E-001:new":  noul(0.9),
		"E-001:hunk": choice("h2", 0.71),
	})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{withNotes(input("E-001"))}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Errors) != 0 {
		t.Fatalf("Errors = %v", resp.Errors)
	}
	got := resp.Verdicts["E-001"].Explanation
	for _, want := range []string{"full: E-001", "Jev hints", "a.go (p=0.82)", "line 12", "func B()", "(p=0.71)", "missing", "(p=0.64)", "E-001/01 (p=0.55)", "0.90"} {
		if !strings.Contains(got, want) {
			t.Errorf("explanation lacks %q:\n%s", want, got)
		}
	}
	if len(resp.Verdicts["E-001"].Evidence) != 0 {
		t.Error("hints became evidence")
	}

	// Round one asks file, kind, note and new; round two the hunks of a.go.
	if len(fast.asked) != 3 {
		t.Fatalf("%d Jev requests, want 3 (triage, probes, hunks)", len(fast.asked))
	}
	probes := fast.asked[1]
	for _, k := range []string{"E-001:file", "E-001:kind", "E-001:note", "E-001:new"} {
		if _, ok := probes[k]; !ok {
			t.Errorf("probe %s not asked", k)
		}
	}
	files, _ := probes["E-001:file"].Criteria.(map[string]string)
	if len(files) != 3 || files["file:a.go"] == "" || files["file:b.go"] == "" || files[optNone] == "" {
		t.Errorf("file options = %v", files)
	}
	hunks, _ := fast.asked[2]["E-001:hunk"].Criteria.(map[string]string)
	if len(hunks) != 2 || !strings.Contains(hunks["h2"], "func B()") {
		t.Errorf("hunk options = %v", hunks)
	}
}

func TestProbes_OnlyViolationsAreProbed(t *testing.T) {
	fast := &fakeFast{probs: map[string][3]float64{
		"E-001": {0.95, 0.01, 0.04}, // cleared
		"E-002": {0.5, 0.4, 0.1},    // to Claude, which finds it compliant
	}}
	full := &fakeFull{verdicts: map[string]ruleeval.Verdict{"E-002": ruleeval.Compliant}}
	p := newTriage(t, fast, full, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{input("E-001"), input("E-002")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(fast.asked) != 1 {
		t.Errorf("%d Jev requests, want 1: no violation to probe", len(fast.asked))
	}
	if strings.Contains(resp.Verdicts["E-002"].Explanation, "Jev hints") {
		t.Error("hints on a rule Claude found compliant")
	}
}

func TestProbes_NoHunkProbeWhenFileUncertain(t *testing.T) {
	fast := violatedFast(map[string]jev.Answer{
		"E-001:file": choice("file:a.go", 0.4),
		"E-001:kind": choice("wrong", 0.5),
		"E-001:new":  noul(0.2),
	})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(fast.asked) != 2 {
		t.Errorf("%d Jev requests, want 2: no hunk round", len(fast.asked))
	}
	if _, ok := fast.asked[1]["E-001:note"]; ok {
		t.Error("note probe asked for a rule without notes")
	}
	if !strings.Contains(resp.Verdicts["E-001"].Explanation, "a.go (p=0.40)") {
		t.Errorf("explanation = %s", resp.Verdicts["E-001"].Explanation)
	}
}

func TestProbes_NoneFileSkipsHunks(t *testing.T) {
	fast := violatedFast(map[string]jev.Answer{"E-001:file": choice(optNone, 0.9)})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	if len(fast.asked) != 2 {
		t.Errorf("%d Jev requests, want 2", len(fast.asked))
	}
}

func TestProbes_FailureKeepsVerdicts(t *testing.T) {
	fast := violatedFast(nil)
	fast.err, fast.failFrom = errors.New("jev: 500"), 2
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["E-001"]; v == nil || v.Verdict != ruleeval.Violated {
		t.Errorf("verdict = %+v", v)
	}
	if len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0].Error(), "probe") {
		t.Errorf("Errors = %v, want the probe failure", resp.Errors)
	}
}

// Probes too large for Jev only cost the hints: the verdict stands, with
// no error, as the probes are optional.
func TestProbes_TooLargeKeepsVerdictsWithoutError(t *testing.T) {
	fast := violatedFast(nil)
	fast.err, fast.failFrom = fmt.Errorf("%w: about 270000 tokens", jev.ErrDoesNotFit), 2
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: probeDiff, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if v := resp.Verdicts["E-001"]; v == nil || v.Verdict != ruleeval.Violated || v.Explanation != "full: E-001" {
		t.Errorf("verdict = %+v, want the full evaluator's, without hints", v)
	}
	if len(resp.Errors) != 0 {
		t.Errorf("Errors = %v, want none", resp.Errors)
	}
}

func TestProbes_ManyFilesGroupedByDirectory(t *testing.T) {
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "diff --git a/d%d/f.go b/d%d/f.go\n--- a/d%d/f.go\n+++ b/d%d/f.go\n@@ -1 +1 @@\n+x\n", i%20, i%20, i%20, i%20)
		fmt.Fprintf(&b, "diff --git a/d%d/g%d.go b/d%d/g%d.go\n--- a/d%d/g%d.go\n+++ b/d%d/g%d.go\n@@ -1 +1 @@\n+x\n", i%20, i, i%20, i, i%20, i, i%20, i)
	}
	fast := violatedFast(map[string]jev.Answer{"E-001:file": choice("dir:d3/", 0.9)})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: b.String(), Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	opts, _ := fast.asked[1]["E-001:file"].Criteria.(map[string]string)
	if len(opts) != 21 || opts["dir:d3/"] == "" {
		t.Errorf("%d options, want 20 directories and none: %v", len(opts), opts)
	}
	if len(fast.asked) != 2 {
		t.Errorf("%d Jev requests, want no hunk round for a directory", len(fast.asked))
	}
	if !strings.Contains(resp.Verdicts["E-001"].Explanation, "d3/ (p=0.90)") {
		t.Errorf("explanation = %s", resp.Verdicts["E-001"].Explanation)
	}
}

func TestProbes_Audit(t *testing.T) {
	lines := strings.Repeat("line\n", 100)
	files := []ruleeval.File{{Path: "a.go", Content: lines}, {Path: "b.go", Content: "package b\n"}}
	fast := violatedFast(map[string]jev.Answer{
		"E-001:file": choice("file:a.go", 0.9),
		"E-001:hunk": choice("r2", 0.6),
	})
	p := newTriage(t, fast, &fakeFull{audit: "a3"}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Files: files, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fast.asked[1]["E-001:new"]; ok {
		t.Error("new-lines probe asked in an audit")
	}
	ranges, _ := fast.asked[2]["E-001:hunk"].Criteria.(map[string]string)
	if len(ranges) != 3 || !strings.Contains(ranges["r2"], "41") {
		t.Errorf("ranges = %v, want 3 of %d lines", ranges, auditRangeLines)
	}
	if !strings.Contains(resp.Verdicts["E-001"].Explanation, "line 41") {
		t.Errorf("explanation = %s", resp.Verdicts["E-001"].Explanation)
	}
}

func TestProbes_ManyDirectoriesGroupedHigher(t *testing.T) {
	var b strings.Builder
	for i := range 300 {
		f := fmt.Sprintf("t%d/s%d/f.go", i%10, i)
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n+x\n", f, f, f, f)
	}
	fast := violatedFast(map[string]jev.Answer{"E-001:file": choice("dir:t3/", 0.9)})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: b.String(), Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	opts, _ := fast.asked[1]["E-001:file"].Criteria.(map[string]string)
	if len(opts) != 11 || opts["dir:t3/"] == "" {
		t.Errorf("%d options, want 10 top directories and none: %v", len(opts), opts)
	}
}

func TestProbes_FileNamedNone(t *testing.T) {
	diff := "diff --git a/none b/none\n--- a/none\n+++ b/none\n@@ -1 +1,2 @@\n+x\n" + probeDiff
	fast := violatedFast(map[string]jev.Answer{"E-001:file": choice("file:none", 0.4)})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: diff, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	opts, _ := fast.asked[1]["E-001:file"].Criteria.(map[string]string)
	if len(opts) != 4 || opts[optNone] == "" || opts["file:none"] == "" {
		t.Errorf("file options = %v, want none apart from the file named none", opts)
	}
	if got := resp.Verdicts["E-001"].Explanation; !strings.Contains(got, "in none (p=0.40)") {
		t.Errorf("explanation = %s", got)
	}
}

func TestProbes_SingleHunkNamedWithoutAsking(t *testing.T) {
	diff := "diff --git a/c.go b/c.go\n--- a/c.go\n+++ b/c.go\n@@ -3 +7,2 @@ func C() {\n+x\n"
	fast := violatedFast(map[string]jev.Answer{"E-001:file": choice("file:c.go", 0.9)})
	p := newTriage(t, fast, &fakeFull{}, Config{})
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: diff, Inputs: []ruleeval.RuleInput{input("E-001")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(fast.asked) != 2 {
		t.Errorf("%d Jev requests, want no hunk round for one hunk", len(fast.asked))
	}
	if got := resp.Verdicts["E-001"].Explanation; !strings.Contains(got, "in c.go (p=0.90), near line 7, hunk") || !strings.Contains(got, "func C()") {
		t.Errorf("explanation = %s", got)
	}
}

func TestProbes_ManyRootFilesGroupedAtRoot(t *testing.T) {
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "diff --git a/f%d.go b/f%d.go\n--- a/f%d.go\n+++ b/f%d.go\n@@ -1 +1 @@\n+x\n", i, i, i, i)
	}
	fast := violatedFast(nil)
	p := newTriage(t, fast, &fakeFull{}, Config{})
	if _, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{Diff: b.String(), Inputs: []ruleeval.RuleInput{input("E-001")}}); err != nil {
		t.Fatal(err)
	}
	opts, _ := fast.asked[1]["E-001:file"].Criteria.(map[string]string)
	if len(opts) != 2 || opts["dir:./"] == "" {
		t.Errorf("file options = %v, want ./ and none", opts)
	}
}
