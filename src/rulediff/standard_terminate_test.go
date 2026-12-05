package rulediff

import (
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// In a Standard Realm a Published rule may go to Terminated with no rule that
// supersedes it: its rules never become Implemented, so it could not end any
// other way (GH #453 item 4.5). Elsewhere RULST-012 still holds.
func TestDiff_RD003_StandardRealmTerminatesPublished(t *testing.T) {
	for _, tc := range []struct {
		name     string
		standard bool
		before   string // successor's state in base and head; "" leaves it out
		wantRD3  bool
	}{
		{"standard, no successor", true, "", false},
		{"standard, Draft successor", true, entity.StateDraft, false},
		{"code, no successor", false, "", true},
		{"code, Draft successor", false, entity.StateDraft, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := makeBase()
			if tc.before != "" {
				base = withSuccessor(tc.before)
			}
			head := makeHead(base)
			head.Rules[1].State = entity.StateTerminated // TSTENT-002: P → T
			res := New(WithStandardRealm(tc.standard)).Diff(base, head)
			if got := countCode(res, "RD003") > 0; got != tc.wantRD3 {
				t.Errorf("RD003 = %v, want %v: %v", got, tc.wantRD3, res.Diagnostics)
			}
		})
	}
}

// The exception covers P→T only: a Standard Realm's rule still can't skip a
// state the machine has no move for.
func TestDiff_RD003_StandardRealmOtherMovesUnchanged(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules[0].State = entity.StateTerminated // TSTENT-001: D → T
	res := New(WithStandardRealm(true)).Diff(base, head)
	assertHasCode(t, res, "RD003")
}

// CompareDir tells the per-file comparison a file is a Standard Realm's only
// when it is one for every source root: a code Realm's file below a stray
// standard manifest keeps RULST-012.
func TestCompareDir_RD003_StandardRealmTermination(t *testing.T) {
	file := func(ver, state string) string {
		return `{"entity":{"id":"STD"},"rule_set":{"version":"` + ver + `"},"rules":[` +
			`{"id":"STD-001","revision":0,"state":"` + state + `","body":"x","clause":"1","added_by":"github:a","added_at":"2026-01-01"}]}`
	}
	stray := `{"realm":{"id":"x","kind":"standard"}}`
	for _, tc := range []struct {
		name    string
		trees   func(state, ver string) tree
		wantRD3 bool
	}{
		{"Standard Realm", func(s, v string) tree { return tree{"realm.json": stdRealm, "STD.json": file(v, s)} }, false},
		{"standard sub-realm", func(s, v string) tree {
			return tree{"realm.json": codeParent, childManifest: stdChild, "app/STD.json": file(v, s)}
		}, false},
		{"code Realm", func(s, v string) tree { return tree{"realm.json": codeRealm, "STD.json": file(v, s)} }, true},
		{"standard for one root only", func(s, v string) tree {
			return tree{"realm.json": codeRealm, "x/realm.json": stray, "x/STD.json": file(v, s)}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := CompareDir(tc.trees(entity.StatePublished, "0.1.0").write(t), tc.trees(entity.StateTerminated, "0.2.0").write(t))
			if got := countCode(res, "RD003") > 0; got != tc.wantRD3 {
				t.Errorf("RD003 = %v, want %v: %v", got, tc.wantRD3, res.Diagnostics)
			}
		})
	}
}
