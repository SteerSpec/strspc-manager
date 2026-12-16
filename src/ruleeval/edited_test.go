package ruleeval_test

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// editedFile is an entity file as `strspc rule` writes it, with a
// sub-entity, so that a test can place a hunk on any of its lines.
const editedFile = `{
  "$schema": "https://steerspec.dev/schemas/entity/v1.json",
  "entity": {
    "id": "NTE",
    "title": "Note"
  },
  "rule_set": {
    "version": "1.0.0"
  },
  "rules": [
    {
      "id": "NTE-001",
      "revision": 0,
      "state": "I",
      "body": "Body one."
    },
    {
      "id": "NTE-002",
      "revision": 0,
      "state": "I",
      "body": "Body two."
    }
  ],
  "sub_entities": [
    {
      "entity": {
        "id": "NTESUB",
        "title": "Sub",
        "parent": "NTE"
      },
      "rules": [
        {
          "id": "NTESUB-001",
          "revision": 0,
          "state": "P",
          "body": "Sub body."
        }
      ],
      "notes": [
        {
          "id": "NTESUB-001/01",
          "rule_ref": "NTESUB-001",
          "type": "rationale",
          "content": "Sub note.",
          "revision": 0
        }
      ]
    }
  ],
  "notes": [
    {
      "id": "NTE-001/01",
      "rule_ref": "NTE-001",
      "type": "rationale",
      "content": "Why one.",
      "added_by": "github:x",
      "added_at": "2026-01-01",
      "revision": 1
    },
    {
      "id": "NTE-002/01",
      "rule_ref": "NTE-002",
      "type": "example",
      "content": "Example two.",
      "revision": 0
    }
  ]
}
`

const editedPath = "rules/core/NTE.json"

// lineOf returns the 1-based number of the line of editedFile holding s,
// the n-th such line from 1.
func lineOf(t *testing.T, s string, n int) int {
	t.Helper()
	for i, l := range strings.Split(editedFile, "\n") {
		if strings.Contains(l, s) {
			if n--; n == 0 {
				return i + 1
			}
		}
	}
	t.Fatalf("no line %q in the fixture", s)
	return 0
}

// fileLine returns line n of editedFile, from 1.
func fileLine(n int) string { return strings.Split(editedFile, "\n")[n-1] }

// editDiff is a git diff of editedPath with hunks.
func editDiff(hunks ...string) string {
	return "diff --git a/" + editedPath + " b/" + editedPath + "\nindex 1..2 100644\n--- a/" + editedPath + "\n+++ b/" + editedPath + "\n" + strings.Join(hunks, "")
}

// replaceHunk is a hunk without context that replaces line n of editedFile,
// once old.
func replaceHunk(n int, old string) string {
	return "@@ -" + strconv.Itoa(n) + " +" + strconv.Itoa(n) + " @@\n-" + old + "\n+" + fileLine(n) + "\n"
}

func editedIDs(edited []ruleeval.EditedRule) []string {
	ids := []string{}
	for _, e := range edited {
		ids = append(ids, e.EntityID+":"+e.Rule.ID)
	}
	return ids
}

var ruleFiles = []ruleeval.RuleFile{{Path: editedPath, Content: editedFile}}

func TestEditedRules_NoteContent(t *testing.T) {
	n := lineOf(t, `"content": "Why one."`, 1)
	got := ruleeval.EditedRules(editDiff(replaceHunk(n, `      "content": "Old why.",`)), ruleFiles)
	if len(got) != 1 {
		t.Fatalf("EditedRules = %v, want NTE-001 alone", editedIDs(got))
	}
	e := got[0]
	if e.Path != editedPath || e.EntityID != "NTE" || e.Rule.ID != "NTE-001" || e.Rule.Body != "Body one." || e.Rule.State != "I" {
		t.Errorf("edited rule = %+v", e)
	}
	if len(e.Notes) != 1 || e.Notes[0].ID != "NTE-001/01" || e.Notes[0].Content != "Why one." {
		t.Errorf("notes = %+v, want NTE-001/01 as the head has it", e.Notes)
	}
}

// A revision bump sits lines away from the note's id; the line alone places
// it, with no context to read an id from.
func TestEditedRules_RevisionFarFromID(t *testing.T) {
	n := lineOf(t, `"revision": 1`, 1)
	got := ruleeval.EditedRules(editDiff(replaceHunk(n, `      "revision": 0`)), ruleFiles)
	if !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-001"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-001]", editedIDs(got))
	}
}

func TestEditedRules_Body(t *testing.T) {
	n := lineOf(t, `"body": "Body two."`, 1)
	got := ruleeval.EditedRules(editDiff(replaceHunk(n, `      "body": "Old two."`)), ruleFiles)
	if len(got) != 1 || got[0].Rule.ID != "NTE-002" || len(got[0].Notes) != 1 || got[0].Notes[0].ID != "NTE-002/01" {
		t.Fatalf("EditedRules = %+v, want NTE-002 with its note", got)
	}
}

func TestEditedRules_NoteAdded(t *testing.T) {
	start := lineOf(t, `"id": "NTE-002/01"`, 1) - 1 // the note's "{"
	var b strings.Builder
	b.WriteString("@@ -" + strconv.Itoa(start-1) + ",1 +" + strconv.Itoa(start-1) + ",8 @@\n")
	b.WriteString("-    }\n+    },\n") // NTE-001/01 gains a comma
	for i := start; i < start+7; i++ {
		b.WriteString("+" + fileLine(i) + "\n")
	}
	got := ruleeval.EditedRules(editDiff(b.String()), ruleFiles)
	// The comma that NTE-001/01's closing brace gains edits no Rule.
	if !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-002"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-002]", editedIDs(got))
	}
}

// addHunk is a hunk that adds lines from to to of editedFile, both
// included, to a file that lacked them.
func addHunk(from, to int) string {
	var b strings.Builder
	b.WriteString("@@ -" + strconv.Itoa(from-1) + ",0 +" + strconv.Itoa(from) + "," + strconv.Itoa(to-from+1) + " @@\n")
	for i := from; i <= to; i++ {
		b.WriteString("+" + fileLine(i) + "\n")
	}
	return b.String()
}

// A Rule the diff adds whole, with every Note, is shown by the diff
// itself; one whose Note the diff does not show still goes as context.
func TestEditedRules_RuleAddedWhole(t *testing.T) {
	ruleFrom := lineOf(t, `"id": "NTE-002"`, 1) - 1
	ruleTo := lineOf(t, `"body": "Body two."`, 1) + 1
	noteFrom := lineOf(t, `"id": "NTE-002/01"`, 1) - 1
	noteTo := noteFrom + 6
	if got := ruleeval.EditedRules(editDiff(addHunk(ruleFrom, ruleTo), addHunk(noteFrom, noteTo)), ruleFiles); len(got) != 0 {
		t.Errorf("EditedRules = %v, want none for a Rule the diff shows whole", editedIDs(got))
	}
	// The closing brace of the last object is often context.
	if got := ruleeval.EditedRules(editDiff(addHunk(ruleFrom, ruleTo), addHunk(noteFrom, noteTo-1)), ruleFiles); len(got) != 0 {
		t.Errorf("EditedRules = %v, want none when only a brace is context", editedIDs(got))
	}
	if got := ruleeval.EditedRules(editDiff(addHunk(ruleFrom, ruleTo)), ruleFiles); !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-002"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-002], whose Note the diff does not show", editedIDs(got))
	}
}

// A removed note is gone from the head: its rule is read from the removed
// lines, and only when the head still holds that rule.
func TestEditedRules_NoteRemoved(t *testing.T) {
	before := lineOf(t, `"id": "NTE-002/01"`, 1) - 1 // NTE-002/01's "{": the removed note sat above it
	h := "@@ -" + strconv.Itoa(before) + ",8 +" + strconv.Itoa(before) + ",1 @@\n" +
		"-    {\n" +
		"-      \"id\": \"NTE-001/02\",\n" +
		"-      \"rule_ref\": \"NTE-001\",\n" +
		"-      \"type\": \"example\",\n" +
		"-      \"content\": \"Gone.\",\n" +
		"-      \"revision\": 0\n" +
		"-    },\n" +
		" " + fileLine(before) + "\n"
	got := ruleeval.EditedRules(editDiff(h), ruleFiles)
	if !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-001"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-001]", editedIDs(got))
	}
	// A removed rule names nothing the head holds.
	h = "@@ -" + strconv.Itoa(before) + ",3 +" + strconv.Itoa(before) + ",1 @@\n" +
		"-      \"id\": \"NTE-009\",\n" +
		"-      \"rule_ref\": \"NTE-009\",\n" +
		" " + fileLine(before) + "\n"
	if got := ruleeval.EditedRules(editDiff(h), ruleFiles); len(got) != 0 {
		t.Errorf("EditedRules = %v, want none for a rule the head lacks", editedIDs(got))
	}
}

func TestEditedRules_SubEntity(t *testing.T) {
	n := lineOf(t, `"content": "Sub note."`, 1)
	got := ruleeval.EditedRules(editDiff(replaceHunk(n, `          "content": "Old.",`)), ruleFiles)
	if len(got) != 1 || got[0].EntityID != "NTESUB" || got[0].Rule.ID != "NTESUB-001" || len(got[0].Notes) != 1 {
		t.Fatalf("EditedRules = %+v, want NTESUB-001 with its note", got)
	}
}

// Rules come in file order, each once, however the hunks are ordered.
func TestEditedRules_OrderAndOnce(t *testing.T) {
	two := lineOf(t, `"body": "Body two."`, 1)
	one := lineOf(t, `"body": "Body one."`, 1)
	note := lineOf(t, `"content": "Why one."`, 1)
	diff := editDiff(replaceHunk(one, "x"), replaceHunk(two, "y"), replaceHunk(note, "z"))
	got := ruleeval.EditedRules(diff, ruleFiles)
	if !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-001", "NTE:NTE-002"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-001 NTE:NTE-002]", editedIDs(got))
	}
}

func TestEditedRules_Nothing(t *testing.T) {
	version := lineOf(t, `"version": "1.0.0"`, 1)
	body := lineOf(t, `"body": "Body one."`, 1)
	added := "@@ -0,0 +1,2 @@\n+{\n+  \"rules\": []\n"
	cases := map[string]struct {
		diff  string
		files []ruleeval.RuleFile
	}{
		"outside any rule": {editDiff(replaceHunk(version, `    "version": "0.9.0"`)), ruleFiles},
		"no rule files":    {editDiff(replaceHunk(body, "x")), nil},
		"other path":       {strings.ReplaceAll(editDiff(replaceHunk(body, "x")), editedPath, "rules/core/RUL.json"), ruleFiles},
		"malformed head":   {editDiff(replaceHunk(body, "x")), []ruleeval.RuleFile{{Path: editedPath, Content: "{"}}},
		// A new file is shown whole by the diff itself.
		"new file": {"diff --git a/" + editedPath + " b/" + editedPath + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + editedPath + "\n" + added, ruleFiles},
		"deleted":  {"diff --git a/" + editedPath + " b/" + editedPath + "\ndeleted file mode 100644\n--- a/" + editedPath + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-{\n", ruleFiles},
		"empty":    {"", ruleFiles},
	}
	for name, tc := range cases {
		if got := ruleeval.EditedRules(tc.diff, tc.files); len(got) != 0 {
			t.Errorf("%s: EditedRules = %v, want none", name, editedIDs(got))
		}
	}
}

func TestEditedRules_Renamed(t *testing.T) {
	n := lineOf(t, `"body": "Body one."`, 1)
	diff := "diff --git a/rules/old/NTE.json b/" + editedPath + "\nsimilarity index 95%\nrename from rules/old/NTE.json\nrename to " + editedPath +
		"\n--- a/rules/old/NTE.json\n+++ b/" + editedPath + "\n" + replaceHunk(n, "x")
	if got := ruleeval.EditedRules(diff, ruleFiles); !reflect.DeepEqual(editedIDs(got), []string{"NTE:NTE-001"}) {
		t.Errorf("EditedRules = %v, want [NTE:NTE-001] under the new path", editedIDs(got))
	}
}

// A plain unified diff has no "diff --git" lines: each of its files starts
// at its "---" line, and a hunk belongs to its own file.
func TestEditedRules_PlainDiff(t *testing.T) {
	one := lineOf(t, `"body": "Body one."`, 1)
	version := lineOf(t, `"version": "1.0.0"`, 1)
	plain := func(path string, hunks ...string) string {
		return "--- a/" + path + "\n+++ b/" + path + "\n" + strings.Join(hunks, "")
	}
	other := "rules/core/RUL.json"
	cases := map[string]struct {
		diff string
		want []string
	}{
		"rule file second": {plain(other, "@@ -1 +1 @@\n-a\n+b\n") + plain(editedPath, replaceHunk(one, "x")), []string{"NTE:NTE-001"}},
		"rule file first":  {plain(editedPath, replaceHunk(version, `    "version": "0.9.0"`)) + plain(other, replaceHunk(one, "x")), []string{}},
	}
	for name, tc := range cases {
		if got := ruleeval.EditedRules(tc.diff, ruleFiles); !reflect.DeepEqual(editedIDs(got), tc.want) {
			t.Errorf("%s: EditedRules = %v, want %v", name, editedIDs(got), tc.want)
		}
	}
}

// compliantA is a batch provider that judges A-001 compliant.
func compliantA() *batchProvider {
	return &batchProvider{responses: map[string]*ruleeval.EvalResponse{"A-001": {Verdict: ruleeval.Compliant}}}
}

// The Evaluator sends the Rules a diff edits with every request of that
// diff, never with an audit, and keys the verdicts on them.
func TestEvaluate_SendsEditedRules(t *testing.T) {
	n := lineOf(t, `"content": "Why one."`, 1)
	diff := editDiff(replaceHunk(n, `      "content": "Old why.",`))
	inputs := []ruleeval.RuleInput{entityInput("A", "A-001", "I")}

	bp := compliantA()
	cache := newMemCache()
	e, err := ruleeval.New(bp, ruleeval.WithRuleFiles(ruleFiles), ruleeval.WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	e.Evaluate(context.Background(), inputs, diff)
	if len(bp.batches) != 1 || !reflect.DeepEqual(editedIDs(bp.batches[0].Edited), []string{"NTE:NTE-001"}) {
		t.Fatalf("batch requests = %+v, want one carrying NTE-001", bp.batches)
	}

	plain, err := ruleeval.New(compliantA(), ruleeval.WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	plain.Evaluate(context.Background(), inputs, diff)
	if len(cache.entries) != 2 {
		t.Errorf("cache holds %d verdicts, want 2: the same diff with and without its edited rules is keyed apart", len(cache.entries))
	}

	mp := &mockProvider{}
	single, err := ruleeval.New(mp, ruleeval.WithRuleFiles(ruleFiles))
	if err != nil {
		t.Fatal(err)
	}
	single.Evaluate(context.Background(), inputs, diff)
	if len(mp.calls) != 1 || !reflect.DeepEqual(editedIDs(mp.calls[0].Edited), []string{"NTE:NTE-001"}) {
		t.Errorf("per-rule requests = %+v, want one carrying NTE-001", mp.calls)
	}

	am := auditMock{&mockProvider{}}
	audit, err := ruleeval.New(am, ruleeval.WithRuleFiles(ruleFiles))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audit.Audit(context.Background(), inputs, []ruleeval.File{{Path: editedPath, Content: editedFile}}); err != nil {
		t.Fatal(err)
	}
	if len(am.calls) != 1 || am.calls[0].Edited != nil {
		t.Errorf("audit requests = %+v, want one without edited rules: the files show them whole", am.calls)
	}
}

// Rule files the diff does not edit leave the keys as they were.
func TestEvaluate_UneditedRuleFilesKeepKeys(t *testing.T) {
	inputs := []ruleeval.RuleInput{entityInput("A", "A-001", "I")}
	diff := "diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n"
	cache := newMemCache()
	for _, opts := range [][]ruleeval.Option{{}, {ruleeval.WithRuleFiles(ruleFiles)}} {
		e, err := ruleeval.New(compliantA(), append(opts, ruleeval.WithCache(cache))...)
		if err != nil {
			t.Fatal(err)
		}
		e.Evaluate(context.Background(), inputs, diff)
	}
	if len(cache.entries) != 1 {
		t.Errorf("cache holds %d verdicts, want 1", len(cache.entries))
	}
}
