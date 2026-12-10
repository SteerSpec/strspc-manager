//go:build bench

package claude_test

import (
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
)

func answer(choice string, pv float64) jev.Answer {
	return jev.Answer{Type: jev.TypeChoice, Choice: choice, Probabilities: map[string]float64{
		"compliant": (1 - pv) / 2, "not_applicable": (1 - pv) / 2, "violated": pv,
	}}
}

// TestJevBenchReport grades canned answers, so the sweep and the report can be
// checked without a key: the clear rule is triage's own, replayed.
func TestJevBenchReport(t *testing.T) {
	lab := func(id, rule string, label ruleeval.Verdict, rep int, a jev.Answer) jevRow {
		return jevRow{Set: "labelled", Case: id, Rep: rep, Rule: rule, Label: label, Answers: map[string]jev.Answer{rule: a, "OTHER-001": answer("compliant", 0)}}
	}
	rows := []jevRow{
		// Cleared under 0.05 and above, not under 0.02.
		lab("v1", "R-001", ruleeval.Violated, 0, answer("compliant", 0.03)),
		// Jev chose violated: never cleared, however low P(violated) is.
		lab("v1", "R-001", ruleeval.Violated, 1, answer("violated", 0.01)),
		// P(violated) exactly at the threshold is kept.
		lab("v2", "R-002", ruleeval.Violated, 0, answer("not_applicable", 0.05)),
		lab("c1", "R-003", ruleeval.Compliant, 0, answer("compliant", 0.08)),
		{Set: "labelled", Case: "c1", Rep: 1, Rule: "R-003", Label: ruleeval.Compliant, Error: "jev: 529"},
		{Set: "prs", Case: "abc1234ffff", Title: "abc1234 fix(x): a subject", Entity: "E", Answers: map[string]jev.Answer{
			"R-001": answer("compliant", 0.01), "R-002": answer("violated", 0.6), "R-003": answer("not_applicable", 0.15),
		}},
	}
	for _, tc := range []struct {
		th   float64
		want jevCounts
	}{
		{0.02, jevCounts{FalseClears: 0, Violated: 3, Cleared: 0, NonViolated: 1, PRCleared: 1, PRAsked: 3}},
		{0.05, jevCounts{FalseClears: 1, Violated: 3, Cleared: 0, NonViolated: 1, PRCleared: 1, PRAsked: 3}},
		{0.10, jevCounts{FalseClears: 2, Violated: 3, Cleared: 1, NonViolated: 1, PRCleared: 1, PRAsked: 3}},
		{0.20, jevCounts{FalseClears: 2, Violated: 3, Cleared: 1, NonViolated: 1, PRCleared: 2, PRAsked: 3}},
	} {
		got, err := jevTally(rows, tc.th)
		if err != nil {
			t.Fatalf("threshold %g: %v", tc.th, err)
		}
		if got != tc.want {
			t.Errorf("threshold %g: got %+v, want %+v", tc.th, got, tc.want)
		}
	}

	report := writeJevReport(rows, []float64{0.02, 0.05, 0.10, 0.20})
	for _, want := range []string{
		"| 0.05 | 1 of 3 |",
		"| v1 | R-001 | violated | compliant, violated | 0.010 | 0.030 |",
		"1 failed call",
		"| abc1234 fix(x): a subject | 3 | 1 (33%) |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}
