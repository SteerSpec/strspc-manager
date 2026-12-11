//go:build bench

package claude_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/claude"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
)

func choice(c string, p float64) jev.Answer {
	return jev.Answer{Type: jev.TypeChoice, Choice: c, Probabilities: map[string]float64{c: p}}
}

func noul(p float64) jev.Answer {
	return jev.Answer{Type: jev.TypeNoul, Noul: &p}
}

// TestJevProbeReport grades canned probe answers, so the grading and the
// report can be checked without a key.
func TestJevProbeReport(t *testing.T) {
	want := func(id string, rep int, wantNew bool, answers map[string]jev.Answer) probeRow {
		return probeRow{
			Case: id, Rep: rep, Rule: "R-001",
			WantFiles: []string{"src/a.go", "docs/SPEC.md"}, WantHunks: []string{"h2"},
			WantKinds: []string{"wrong", "missing"}, WantNew: wantNew, Answers: answers,
		}
	}
	rows := []probeRow{
		// All right.
		want("c1", 0, true, map[string]jev.Answer{
			"file": choice("file:src/a.go", 0.8), "hunk": choice("h2", 0.7), "kind": choice("wrong", 0.6), "new": noul(0.9),
		}),
		// No file named, a kind outside the accepted set, new under 0.5.
		want("c1", 1, true, map[string]jev.Answer{
			"file": choice("none", 0.5), "kind": choice("forbidden", 0.5), "new": noul(0.3),
		}),
		// The second accepted file, too unsure for the hunk question; the
		// second accepted kind; pre-existing, rightly.
		want("c2", 0, false, map[string]jev.Answer{
			"file": choice("file:docs/SPEC.md", 0.4), "kind": choice("missing", 0.5), "new": noul(0.2),
		}),
		// A wrong file whose hunk was asked: the hunk is wrong whatever its name.
		want("c2", 1, false, map[string]jev.Answer{
			"file": choice("file:src/b.go", 0.7), "hunk": choice("h2", 0.9), "kind": choice("wrong", 0.4), "new": noul(0.4),
		}),
		// Gave nothing to grade.
		{Case: "c2", Rep: 2, Rule: "R-001", Error: "boom"},
	}

	c := probeTally(rows)
	if want := (probeCounts{Runs: 4, FileRight: 2, HunkAsked: 2, HunkRight: 1, KindRight: 3, NewAsked: 4, NewRight: 3}); c != want {
		t.Errorf("probeTally = %+v, want %+v", c, want)
	}

	report := writeProbeReport(rows)
	for _, s := range []string{
		"5 runs of up to 3 calls",
		"1 failed run.",
		"| file | 2 of 4 (50%) |",
		"| hunk | 1 of 2 (50%) |",
		"| kind | 3 of 4 (75%) |",
		"| new or pre-existing | 3 of 4 (75%) |",
		"| c1 | R-001 | 1 of 2 | 1 of 1 | 1 of 2 | 1 of 2 | wrong, forbidden |",
		"| c2 | R-001 | 1 of 2 | 0 of 1 | 2 of 2 | 2 of 2 | missing, wrong |",
		"- c2 run 2: boom",
	} {
		if !strings.Contains(report, s) {
			t.Errorf("report lacks %q:\n%s", s, report)
		}
	}
}

// TestJevProbeCases checks the cases without a key: each spans several
// files, and its labelled hunks are hunks of its first accepted file, which
// has more than one, so the hunk probe can be asked.
func TestJevProbeCases(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range probeCases {
		if seen[c.ID] {
			t.Errorf("case %s: duplicate ID", c.ID)
		}
		seen[c.ID] = true
		hunks := map[string]int{}
		for _, f := range claude.SplitDiff(c.Diff) {
			hunks[f.Path] = len(f.Hunks)
		}
		if len(hunks) < 2 {
			t.Errorf("case %s: %d file(s), want several", c.ID, len(hunks))
		}
		if len(c.Files) == 0 || len(c.Kinds) == 0 || len(c.Hunks) == 0 {
			t.Errorf("case %s: missing labels", c.ID)
			continue
		}
		n, ok := hunks[c.Files[0]]
		if !ok || n < 2 {
			t.Errorf("case %s: %s has %d hunk(s) in the diff, want several", c.ID, c.Files[0], n)
		}
		for _, h := range c.Hunks {
			if i, err := strconv.Atoi(strings.TrimPrefix(h, "h")); err != nil || !strings.HasPrefix(h, "h") || i < 1 || i > n {
				t.Errorf("case %s: hunk %q is not one of h1 to h%d", c.ID, h, n)
			}
		}
		for _, f := range c.Files {
			if _, ok := hunks[f]; !ok && f != "none" {
				t.Errorf("case %s: accepted file %s is not in the diff", c.ID, f)
			}
		}
		for _, k := range c.Kinds {
			if !slices.Contains([]string{"missing", "forbidden", "wrong", "incomplete"}, k) {
				t.Errorf("case %s: %q is not a kind the probe offers", c.ID, k)
			}
		}
	}
}

// TestJevProbeRun runs a case through triage against a fake Jev, which
// answers every probe right, and checks that the answers of all three
// requests (triage, probes, hunk) are recorded and graded.
func TestJevProbeRun(t *testing.T) {
	c := probeCases[slices.IndexFunc(probeCases, func(c probeCase) bool { return c.ID == "goconv007-third-hunk" })]
	right := map[string]string{"": "violated", "file": "file:" + c.Files[0], "hunk": c.Hunks[0], "kind": c.Kinds[0]}
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var req struct {
			Questions map[string]struct {
				Type     string         `json:"type"`
				Criteria map[string]any `json:"criteria"`
			} `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		answers := map[string]any{}
		for name, q := range req.Questions {
			_, probe, _ := strings.Cut(name, ":")
			if q.Type == jev.TypeNoul {
				answers[name] = map[string]any{"type": q.Type, "noul": 0.9}
				continue
			}
			pick := right[probe]
			probs := map[string]float64{}
			for k := range q.Criteria {
				probs[k] = 0.1 / float64(len(q.Criteria)-1)
			}
			probs[pick] = 0.9
			answers[name] = map[string]any{"type": q.Type, "choice": pick, "confidence": 0.9, "probabilities": probs}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": jev.DefaultModel, "answers": answers, "usage": map[string]int{"input_tokens": 100, "output_tokens": 5}})
	}))
	defer srv.Close()

	in := ruleeval.RuleInput{EntityID: "GOCONV", Rule: entity.Rule{ID: c.Rule, Body: "Exported identifiers MUST carry a doc comment starting with their name."}}
	r := probeRun(t.Context(), c, 0, in, jev.Config{APIKey: "test", BaseURL: srv.URL})
	if r.Error != "" || len(r.Warnings) > 0 {
		t.Fatalf("probeRun: error %q, warnings %v", r.Error, r.Warnings)
	}
	if requests != 3 {
		t.Errorf("%d requests, want 3: triage, probes, hunk", requests)
	}
	for _, p := range []string{"file", "hunk", "kind", "new"} {
		if _, ok := r.Answers[p]; !ok {
			t.Errorf("no %s answer recorded: %v", p, r.Answers)
		}
	}
	if !strings.Contains(r.Hint, "near line") || !strings.Contains(r.Hint, "kind: missing") {
		t.Errorf("hint = %q", r.Hint)
	}
	if r.InputTokens != 300 {
		t.Errorf("InputTokens = %d, want 300", r.InputTokens)
	}
	if got, want := probeTally([]probeRow{r}), (probeCounts{Runs: 1, FileRight: 1, HunkAsked: 1, HunkRight: 1, KindRight: 1, NewAsked: 1, NewRight: 1}); got != want {
		t.Errorf("probeTally = %+v, want %+v", got, want)
	}
}
