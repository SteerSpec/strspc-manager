package plan

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

func TestDiff_FitsOneRequest(t *testing.T) {
	diff := fileDiff("a.go", hunk(1, "x"))
	chunks, block, errs := Diff(diff, nil, 1<<20)
	if len(chunks) != 1 || len(errs) != 0 {
		t.Fatalf("chunks=%d errs=%v", len(chunks), errs)
	}
	if got, want := block(chunks[0]), prompt.DiffBlock(diff); got != want {
		t.Errorf("a diff that fits is rendered whole:\n%s", got)
	}
}

// Every chunk fits the budget once rendered as its block, tags included,
// whether the diff fits whole or is split (strspc-manager-vho8).
func TestDiff_BlockFitsTheBudget(t *testing.T) {
	var lines []string
	for i := range 40 {
		lines = append(lines, strings.Repeat("x", i))
	}
	diff := fileDiff("a.go", hunk(1, lines...)) + fileDiff("b.go", hunk(1, lines[:20]...))
	// The Rules a diff edits go with it and take part of the budget too.
	edited := []ruleeval.EditedRule{editedRule("a.go", "A-001", 30), editedRule("b.go", "B-001", 10)}
	for budget := 50; budget <= EstimateTokens(diff)+20; budget++ {
		chunks, block, _ := Diff(diff, edited, budget)
		for _, c := range chunks {
			if n := EstimateTokens(block(c)); n > budget {
				t.Fatalf("budget %d: a block of ~%d tokens", budget, n)
			}
		}
	}
}

func TestDiff_SplitListsEveryFile(t *testing.T) {
	a := fileDiff("a.go", hunk(1, strings.Repeat("a", 300)))
	b := fileDiff("b.go", hunk(1, strings.Repeat("b", 300)))
	chunks, block, errs := Diff(a+b, nil, EstimateTokensForBytes(700))
	if len(chunks) != 2 || len(errs) != 0 {
		t.Fatalf("chunks=%d errs=%v", len(chunks), errs)
	}
	for _, c := range chunks {
		got := block(c)
		if !strings.Contains(got, "a.go") || !strings.Contains(got, "b.go") {
			t.Errorf("a part must list every file of the diff:\n%s", got)
		}
	}
}

func TestDiff_ReportsOversizeHunkAndUnlistedFiles(t *testing.T) {
	big := fileDiff("big.go", hunk(1, strings.Repeat("x", 4000)))
	var many strings.Builder
	for i := range 60 {
		many.WriteString(fileDiff(strings.Repeat("d", 40)+itoa(i)+".go", hunk(1, "y")))
	}
	_, _, errs := Diff(big+many.String(), nil, EstimateTokensForBytes(1200))
	var hunkErr, listErr bool
	for _, err := range errs {
		hunkErr = hunkErr || strings.Contains(err.Error(), "hunk in big.go")
		listErr = listErr || strings.Contains(err.Error(), "too large to list every file")
	}
	if !hunkErr || !listErr {
		t.Errorf("want the oversize hunk and the capped file list reported, got %v", errs)
	}
}

// editedRule is a Rule of the file path, with a body of n bytes, that a
// diff edits.
func editedRule(path, id string, n int) ruleeval.EditedRule {
	return ruleeval.EditedRule{Path: path, EntityID: "E", Rule: entity.Rule{ID: id, State: "I", Body: strings.Repeat("b", n)},
		Notes: []entity.Note{{ID: id + "/01", RuleRef: id, Type: "rationale", Content: "why"}}}
}

// The Rules a diff edits follow it in its block, as context.
func TestDiff_EditedRulesFollowTheDiff(t *testing.T) {
	diff := fileDiff("rules/A.json", hunk(1, "x"))
	edited := []ruleeval.EditedRule{editedRule("rules/A.json", "A-001", 10)}
	chunks, block, errs := Diff(diff, edited, 1<<20)
	if len(chunks) != 1 || len(errs) != 0 {
		t.Fatalf("chunks=%d errs=%v", len(chunks), errs)
	}
	if got, want := block(chunks[0]), prompt.DiffBlock(diff)+prompt.EditedRulesBlock(edited); got != want {
		t.Errorf("block =\n%s\nwant\n%s", got, want)
	}
}

// A part of a split diff carries the Rules of the files it shows, and no
// other.
func TestDiff_EditedRulesOfThePartOnly(t *testing.T) {
	a := fileDiff("rules/A.json", hunk(1, strings.Repeat("a", 600)))
	b := fileDiff("b.go", hunk(1, strings.Repeat("b", 600)))
	edited := []ruleeval.EditedRule{editedRule("rules/A.json", "A-001", 10)}
	chunks, block, errs := Diff(a+b, edited, EstimateTokensForBytes(1300))
	if len(chunks) != 2 || len(errs) != 0 {
		t.Fatalf("chunks=%d errs=%v", len(chunks), errs)
	}
	if got := block(chunks[0]); !strings.Contains(got, "### A-001") {
		t.Errorf("the part showing rules/A.json lacks its edited rule:\n%s", got)
	}
	if got := block(chunks[1]); strings.Contains(got, "<edited_rules>") {
		t.Errorf("the part showing b.go alone carries edited rules:\n%s", got)
	}
}

// Edited Rules take at most a share of the diff budget; those left out are
// reported, so the result does not pass as complete.
func TestDiff_EditedRulesCapped(t *testing.T) {
	diff := fileDiff("rules/A.json", hunk(1, "x"))
	small, huge := editedRule("rules/A.json", "A-001", 10), editedRule("rules/A.json", "A-002", 4000)
	chunks, block, errs := Diff(diff, []ruleeval.EditedRule{huge, small}, EstimateTokensForBytes(4000))
	if len(chunks) != 1 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "1 of 2 rules the diff edits") {
		t.Fatalf("chunks=%d errs=%v, want the left-out rule reported", len(chunks), errs)
	}
	got := block(chunks[0])
	if !strings.Contains(got, "### A-001") || strings.Contains(got, "### A-002") {
		t.Errorf("block should carry A-001 and leave A-002 out:\n%s", got)
	}
}

func TestRunAll(t *testing.T) {
	var calls atomic.Int32
	if err := RunAll(context.Background(), 2, 5, func(context.Context, int) error {
		calls.Add(1)
		return nil
	}); err != nil || calls.Load() != 5 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}

	boom := errors.New("boom")
	err := RunAll(context.Background(), 1, 5, func(_ context.Context, i int) error {
		if i == 1 {
			return boom
		}
		return nil
	})
	if !errors.Is(err, boom) {
		t.Errorf("the failure is reported, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RunAll(ctx, 0, 3, func(context.Context, int) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("an outside cancellation is reported, got %v", err)
	}
}

// A failure while the scheduler waits for a slot stops the scheduling: the
// failing call cancels before it frees its slot, so no call starts after it.
func TestRunAll_NoCallAfterFailure(t *testing.T) {
	var started atomic.Int32
	err := RunAll(context.Background(), 1, 5, func(_ context.Context, i int) error {
		started.Add(1)
		if i == 0 {
			return errors.New("boom")
		}
		return nil
	})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v, want boom", err)
	}
	if n := started.Load(); n != 1 {
		t.Errorf("%d calls started, want 1: none after the failure", n)
	}
}
